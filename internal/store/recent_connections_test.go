package store

import (
	"path/filepath"
	"slices"
	"testing"

	"netdog/internal/domain"
)

func TestRecentConnectionsPersistOnDevice(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if history, err := s.LoadRecentConnections(); len(history) != 0 || err != nil {
		t.Fatalf("vault without history loaded %v, %v", history, err)
	}
	want := domain.RecentConnections{
		{Kind: domain.HostConnection, ID: "test"},
		{Kind: domain.ProxmoxConnectionKind, ID: "test"},
		{Kind: domain.SQLiteFileConnection, ID: filepath.Join(dir, "records.sqlite")},
	}
	if err := s.SaveRecentConnections(want); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.LoadRecentConnections()
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("reopened history = %v, err = %v", got, err)
	}
	if _, found, err := reopened.Load(); found || err != nil {
		t.Fatalf("writing history created a vault, found = %t, err = %v", found, err)
	}
}
