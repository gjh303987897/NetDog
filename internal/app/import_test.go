package app

import (
	"os"
	"path/filepath"
	"testing"

	"netcatty/internal/store"
)

func TestImportNetcattyExport(t *testing.T) {
	source := filepath.Join(t.TempDir(), "export.json")
	if err := os.WriteFile(source, []byte(`{"hosts":[{"id":"imported","hostname":"imported.example.net","username":"ops"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	app := New()
	if err := app.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	count, err := app.Import(source)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 || len(app.Hosts) != 1 || app.Hosts[0].Label != "imported.example.net" {
		t.Fatalf("count=%d hosts=%+v", count, app.Hosts)
	}
}
