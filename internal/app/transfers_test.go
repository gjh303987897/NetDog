package app

import (
	"os"
	"path/filepath"
	"testing"

	"netcatty/internal/domain"
)

func TestTransferQueueCancelRetry(t *testing.T) {
	local := filepath.Join(t.TempDir(), "hello.txt")
	if err := os.WriteFile(local, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := New()
	app.QueueUpload([]string{local}, "/srv")
	transfers := app.Transfers()
	if len(transfers) != 1 || transfers[0].Status != domain.TransferQueued || transfers[0].Total != 5 {
		t.Fatalf("transfers = %+v", transfers)
	}
	app.CancelTransfer(transfers[0].ID)
	if got := app.Transfers()[0].Status; got != domain.TransferCanceled {
		t.Fatalf("status = %q", got)
	}
	app.RetryTransfer(transfers[0].ID)
	if got := app.Transfers()[0].Status; got != domain.TransferQueued {
		t.Fatalf("status = %q", got)
	}
	app.ClearFinishedTransfers()
	if len(app.Transfers()) != 1 {
		t.Fatal("queued transfer was cleared")
	}
}

func TestQueueUploadExpandsDirectory(t *testing.T) {
	root := filepath.Join(t.TempDir(), "bundle")
	if err := os.MkdirAll(filepath.Join(root, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"one.txt", "nested/two.txt"} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(file), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app := New()
	app.QueueUpload([]string{root}, "/srv")
	transfers := app.Transfers()
	if len(transfers) != 2 {
		t.Fatalf("transfers = %+v", transfers)
	}
	if transfers[0].RemotePath != "/srv/bundle/nested/two.txt" || transfers[1].RemotePath != "/srv/bundle/one.txt" {
		t.Fatalf("remote paths = %q, %q", transfers[0].RemotePath, transfers[1].RemotePath)
	}
}
