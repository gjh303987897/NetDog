package store

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"netdog/internal/domain"
)

func TestDatabaseConnectionsEncryptedAndDeviceLocal(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenWithKey(dir, [32]byte{1})
	if err != nil {
		t.Fatal(err)
	}
	profiles := []domain.DatabaseConnection{
		{ID: "db", Engine: domain.MariaDB, Host: "private-db.example", Password: "database-password", JumpHostID: "jump", TLS: true, AllowEdits: true},
		{ID: "mongo", Engine: domain.MongoDB, Database: "inventory", AuthDatabase: "admin", Username: "reader", Password: "mongo-password"},
		// Retired connection profiles still round-trip through encrypted storage.
		{ID: "duck", Engine: "DuckDB", File: "/files/demo.duckdb", AllowEdits: true},
	}
	if err := s.SaveDatabaseConnections(profiles); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, databaseConnectionsFile))
	if err != nil || bytes.Contains(raw, []byte(profiles[0].Password)) || bytes.Contains(raw, []byte(profiles[0].Host)) {
		t.Fatalf("database profile is not encrypted: %v", err)
	}
	loaded, err := s.LoadDatabaseConnections()
	if err != nil || !slices.Equal(loaded, profiles) {
		t.Fatalf("profile did not round-trip: %v", err)
	}
	if _, found, err := s.Load(); found || err != nil {
		t.Fatalf("database credentials entered the sync vault: %v", err)
	}
	wrongKey, err := OpenWithKey(dir, [32]byte{2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wrongKey.LoadDatabaseConnections(); err == nil {
		t.Fatal("a different key opened the database connection store")
	}
	if err := s.SaveDatabaseConnections(nil); err != nil {
		t.Fatal(err)
	}
	if profiles, err := s.LoadDatabaseConnections(); len(profiles) != 0 || err != nil {
		t.Fatalf("database connection removal failed: %v", err)
	}
}
