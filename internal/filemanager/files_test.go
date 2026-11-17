package filemanager

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"netcatty/internal/domain"
	"netcatty/internal/testutil/sshtest"
	sftptransport "netcatty/internal/transport/sftp"
)

func writeFixture(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLocalOperationsNeverOverwriteOrFollowCopiedLinks(t *testing.T) {
	fs, ctx, dir := Local(), context.Background(), t.TempDir()
	src, dst := filepath.Join(dir, "source"), filepath.Join(dir, "destination")
	if err := fs.Mkdir(src); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(src, "notes.txt"), "source")
	if err := Copy(ctx, fs, src, fs, dst); err != nil {
		t.Fatal(err)
	}
	if err := Copy(ctx, fs, filepath.Join(src, "notes.txt"), fs, filepath.Join(dst, "notes.txt")); !errors.Is(err, os.ErrExist) {
		t.Fatalf("copy collision: %v", err)
	}
	if err := fs.Rename(src, dst); !errors.Is(err, os.ErrExist) {
		t.Fatalf("rename collision: %v", err)
	}
	if err := Copy(ctx, fs, src, Local(), filepath.Join(src, "nested")); err == nil {
		t.Fatal("copied directory into itself")
	}
	renamed := filepath.Join(dir, "renamed")
	if err := fs.Rename(dst, renamed); err != nil {
		t.Fatal(err)
	}
	if err := fs.Remove(ctx, renamed); err != nil {
		t.Fatal(err)
	}
	if err := fs.Remove(ctx, string(filepath.Separator)); err == nil {
		t.Fatal("root removal was accepted")
	}
	if runtime.GOOS != "windows" {
		alias := filepath.Join(dir, "alias")
		if err := os.Symlink(src, alias); err != nil {
			t.Fatal(err)
		}
		if err := Copy(ctx, fs, src, fs, filepath.Join(alias, "nested")); err == nil {
			t.Fatal("copied through a symlink back into source")
		}
		if err := Copy(ctx, fs, alias, fs, filepath.Join(dir, "link-copy")); err == nil {
			t.Fatal("copy followed a symlink")
		}
		if err := fs.Remove(ctx, alias); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(src, "notes.txt")); err != nil {
			t.Fatal("removing symlink affected its target:", err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := Copy(canceled, fs, src, fs, filepath.Join(dir, "canceled")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestBoundedPreviewAndLocalDefaultApplication(t *testing.T) {
	fs, dir := Local(), t.TempDir()
	file := filepath.Join(dir, "large.txt")
	// The final preview byte splits a multi-byte rune.
	writeFixture(t, file, strings.Repeat("a", PreviewLimit-1)+"中文")
	text, err := fs.Preview(context.Background(), file)
	if err != nil || len(text) != PreviewLimit-1 {
		t.Fatalf("preview size=%d err=%v", len(text), err)
	}
	binary := filepath.Join(dir, "binary")
	writeFixture(t, binary, "\x00not text")
	if _, err := fs.Preview(context.Background(), binary); err == nil {
		t.Fatal("binary file was previewed as text")
	}
	opened := ""
	if err := fs.OpenExternal(context.Background(), file, t.TempDir(), func(name string) error {
		opened = name
		return nil
	}); err != nil || opened != file {
		t.Fatalf("open=%q err=%v", opened, err)
	}
}

func TestSFTPPathSyntaxIsIndependentOfDesktopPlatform(t *testing.T) {
	fs := Remote(&sftptransport.Client{})
	for _, tc := range []struct{ base, input, want string }{
		{"/srv/app", "../logs", "/srv/logs"},
		{"C:/Users/ops", `..\data`, "C:/Users/data"},
		{"C:/", "../../logs", "C:/logs"},
		{"/C:/Users/ops", `D:\data`, "/D:/data"},
	} {
		got, err := fs.Resolve(tc.base, tc.input)
		if err != nil || got != tc.want {
			t.Fatalf("Resolve(%q, %q)=%q %v", tc.base, tc.input, got, err)
		}
	}
	for _, root := range []string{"/", "C:/", "/C:/"} {
		if parent := fs.Parent(root); parent != root {
			t.Fatalf("root %q has parent %q", root, parent)
		}
	}
}

func remoteFixture(t *testing.T) (*FS, *sftptransport.Client) {
	t.Helper()
	target := sshtest.Start(t, "files-target", nil)
	jump := sshtest.Start(t, "files-jump", map[string]string{
		"files.internal:22": net.JoinHostPort(target.Host.Hostname, strconv.Itoa(target.Host.Port)),
	})
	host := target.Host
	host.Hostname, host.Port, host.JumpHostID = "files.internal", 22, jump.Host.ID
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := sftptransport.DialRouteWithApproval(ctx, []domain.Host{jump.Host, host}, "", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	fs := Remote(client)
	t.Cleanup(func() { _ = fs.Close() })
	return fs, client
}

func TestSFTPThroughJumpFileOperationsAndDefaultOpen(t *testing.T) {
	fs, raw := remoteFixture(t)
	ctx := context.Background()
	if err := fs.Mkdir("/source"); err != nil {
		t.Fatal(err)
	}
	if err := raw.Write("/source/notes.txt", []byte("remote contents")); err != nil {
		t.Fatal(err)
	}
	if err := Copy(ctx, fs, "/source", fs, "/copied"); err != nil {
		t.Fatal(err)
	}
	if err := fs.Rename("/copied/notes.txt", "/copied/renamed.txt"); err != nil {
		t.Fatal(err)
	}
	if err := raw.Write("/copied/existing.txt", []byte("keep")); err != nil {
		t.Fatal(err)
	}
	if err := fs.Rename("/copied/renamed.txt", "/copied/existing.txt"); !errors.Is(err, os.ErrExist) {
		t.Fatalf("remote collision: %v", err)
	}
	text, err := fs.Preview(ctx, "/copied/renamed.txt")
	if err != nil || text != "remote contents" {
		t.Fatalf("preview=%q err=%v", text, err)
	}
	local := t.TempDir()
	if err := Copy(ctx, fs, "/source", Local(), filepath.Join(local, "download")); err != nil {
		t.Fatal(err)
	}
	if err := Copy(ctx, Local(), filepath.Join(local, "download"), fs, "/uploaded"); err != nil {
		t.Fatal(err)
	}
	cache, opened := t.TempDir(), ""
	if err := fs.OpenExternal(ctx, "/source/notes.txt", cache, func(name string) error {
		opened = name
		data, err := os.ReadFile(name)
		if err != nil || string(data) != "remote contents" {
			t.Errorf("staged contents: %q %v", data, err)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if filepath.Base(opened) != "notes.txt" || !strings.HasPrefix(opened, cache+string(filepath.Separator)) {
		t.Fatalf("staged path=%q", opened)
	}
	if err := fs.Remove(ctx, "/source"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(opened); err != nil {
		t.Fatal("external copy was removed too early:", err)
	}
	remote, err := raw.Read("/uploaded/notes.txt", 1024)
	if err != nil || string(remote) != "remote contents" {
		t.Fatalf("upload: %q %v", remote, err)
	}
}
