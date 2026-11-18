package storage

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"netcatty/internal/domain"
)

func TestSMBRejectsPathsOutsideTheShare(t *testing.T) {
	for _, path := range []string{"/../file", "/dir//file", `/dir\file`, "/file:stream", "relative.txt"} {
		if _, err := smbPath(path); !errors.Is(err, os.ErrInvalid) {
			t.Errorf("accepted SMB path %q", path)
		}
	}
}

// Run against a writable test share. The test removes the unique file it uploads.
func TestSMBIntegration(t *testing.T) {
	host := os.Getenv("NETCATTY_TEST_SMB_HOST")
	if host == "" {
		t.Skip("NETCATTY_TEST_SMB_HOST is unset")
	}
	ctx := context.Background()
	client, err := New(ctx, domain.StorageConnection{Protocol: domain.StorageSMB, SMBHost: host,
		SMBPort: os.Getenv("NETCATTY_TEST_SMB_PORT"), SMBShare: os.Getenv("NETCATTY_TEST_SMB_SHARE"),
		Username: os.Getenv("NETCATTY_TEST_SMB_USER"), Password: os.Getenv("NETCATTY_TEST_SMB_PASSWORD")})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	share := client.(*smbStorage).share
	folder := "netcatty-test-" + rand.Text()
	if err := share.Mkdir(ctx, folder, 0o700); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := share.Remove(ctx, folder); err != nil {
			t.Error(err)
		}
	}()
	directory := "/" + folder + "/"
	name := directory + "notes.txt"
	incomplete := name + ".incomplete"
	if err := client.Upload(ctx, incomplete, strings.NewReader("partial"), 20); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal("expected an incomplete upload to fail", err)
	}
	if _, err := client.Stat(ctx, incomplete); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("incomplete upload was published", err)
	}
	if err := client.Upload(ctx, name, strings.NewReader("hello"), 5); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := share.Remove(ctx, folder+`\notes.txt`); err != nil {
			t.Error(err)
		}
	}()
	if err := client.Upload(ctx, name, strings.NewReader("replacement"), 11); !errors.Is(err, os.ErrExist) {
		t.Fatal("exclusive upload did not reject a duplicate", err)
	}
	listed, err := client.List(ctx, directory)
	if err != nil || !slices.ContainsFunc(listed, func(entry domain.FileEntry) bool { return entry.Path == name && entry.Size == 5 }) {
		t.Fatal("uploaded file missing from listing", err)
	}
	if slices.ContainsFunc(listed, func(entry domain.FileEntry) bool { return strings.HasPrefix(entry.Name, ".netcatty-upload-") }) {
		t.Fatal("an incomplete upload was not cleaned up")
	}
	info, err := client.Stat(ctx, name)
	if err != nil || info.Size() != 5 || !info.Mode().IsRegular() {
		t.Fatal("stat did not return uploaded file", err)
	}
	checkDownload(t, client, name)
	file, err := client.Open(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data := make([]byte, 3)
	if _, err := file.(io.ReaderAt).ReadAt(data, 2); err != nil || string(data) != "llo" {
		t.Fatalf("random read = %q, %v", data, err)
	}
}
