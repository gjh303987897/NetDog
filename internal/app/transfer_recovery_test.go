package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"netcatty/internal/domain"
	"netcatty/internal/store"
	"netcatty/internal/testutil/sshtest"
)

func waitTransfer(t *testing.T, a *App, id string, status domain.TransferStatus) domain.Transfer {
	t.Helper()
	deadline := time.Now().Add(7 * time.Second)
	for time.Now().Before(deadline) {
		for _, task := range a.Transfers() {
			if task.ID == id && task.Status == status {
				return task
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("transfer %s did not reach %s: %+v", id, status, a.Transfers())
	return domain.Transfer{}
}

func TestTransferRecoversStagedDownloadAndKeepsExistingFile(t *testing.T) {
	server := sshtest.Start(t, "files", nil)
	route := newTransferRoute([]domain.Host{server.Host}, "", false, "")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := route.dial(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	contents := bytes.Repeat([]byte("netcatty\n"), 12_000)
	if err := client.Write("/data.txt", contents); err != nil {
		t.Fatal(err)
	}
	info, err := client.Lstat("/data.txt")
	if err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
	vault, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	initial := New()
	initial.loadTransferTasks(vault)
	dir := t.TempDir()
	target := filepath.Join(dir, "data.txt")
	if err := initial.queueTransferTasks(route, []domain.Transfer{{RemotePath: "/data.txt", LocalPath: target, Direction: domain.TransferDownload, DownloadRoot: dir}}); err != nil {
		t.Fatal(err)
	}
	id := initial.Transfers()[0].ID
	if err := initial.rememberTransferSource(id, info); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(dir, ".netcatty-part-"+id)
	if err := os.WriteFile(stage, contents[:75000], 0o600); err != nil {
		t.Fatal(err)
	}
	initial.PauseTransfer(id)
	initial.stopTransfers()

	a := New()
	t.Cleanup(a.CloseAll)
	a.loadTransferTasks(vault)
	a.activateTransfers(route)
	waitTransfer(t, a, id, domain.TransferPaused)
	if err := os.WriteFile(target, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.RetryTransfer(id)
	waitTransfer(t, a, id, domain.TransferConflict)
	a.keepBothTransfer(id)
	task := waitTransfer(t, a, id, domain.TransferDone)
	if task.Done != int64(len(contents)) || !task.Alternate {
		t.Fatalf("completion = %+v", task)
	}
	got, err := os.ReadFile(alternateTransferPath(target, id))
	if err != nil || !bytes.Equal(got, contents) {
		t.Fatalf("continued download: bytes=%d, err=%v", len(got), err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "existing" {
		t.Fatalf("changed original: %q %v", got, err)
	}
	if _, err := os.Stat(stage); !os.IsNotExist(err) {
		t.Fatalf("stage still exists: %v", err)
	}
}

func TestTransferReconnectsOnlyOriginalSSHRoute(t *testing.T) {
	server := sshtest.Start(t, "files", nil)
	route := newTransferRoute([]domain.Host{server.Host}, "", false, "")
	source := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(source, []byte("upload"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := New()
	t.Cleanup(a.CloseAll)
	server.RejectNew.Store(true)
	a.activateTransfers(route)
	if err := a.queueUploads(context.Background(), route, []string{source}, "/", false); err != nil {
		t.Fatal(err)
	}
	id := a.Transfers()[0].ID
	waitTransfer(t, a, id, domain.TransferWaiting)
	other := server.Host
	other.Username += "-different"
	a.activateTransfers(newTransferRoute([]domain.Host{other}, "", false, ""))
	waitTransfer(t, a, id, domain.TransferWaiting)
	server.RejectNew.Store(false)
	a.activateTransfers(route)
	waitTransfer(t, a, id, domain.TransferDone)
	client, err := route.dial(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if got, err := client.Read("/file.txt", 1024); err != nil || string(got) != "upload" {
		t.Fatalf("reconnected upload: %q, %v", got, err)
	}
}
