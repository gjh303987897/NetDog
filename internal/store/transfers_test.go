package store

import (
	"os"
	"path/filepath"
	"testing"

	"netcatty/internal/domain"
)

func TestTransferTasksAreDeviceLocal(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := domain.Transfer{ID: "copy", HostID: "remote", Route: "identity", LocalPath: "/local/file", RemotePath: "/server/file", Status: domain.TransferPaused}
	if err := s.SaveTransfers([]domain.Transfer{want}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTransfers([]domain.Transfer{want}); err != nil {
		t.Fatalf("replace queue snapshot: %v", err)
	}
	loaded, err := s.LoadTransfers()
	if err != nil || len(loaded) != 1 || loaded[0] != want {
		t.Fatalf("loaded = %+v, %v", loaded, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "vault.json")); !os.IsNotExist(err) {
		t.Fatalf("transfer tasks modified the vault: %v", err)
	}
}
