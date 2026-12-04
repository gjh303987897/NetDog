package app

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/store"
)

func assertEmptyVault(t *testing.T, app *App) {
	t.Helper()
	if len(app.Hosts)+len(app.Keys)+len(app.Snippets)+len(app.Known)+len(app.Ports) != 0 {
		t.Fatal("new vault contains sample data")
	}
}

func TestFirstLaunchStartsAndStaysEmpty(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "native"))
	if err != nil {
		t.Fatal(err)
	}
	app := New()
	assertEmptyVault(t, app)
	if app.Selected != "" || len(app.Sessions) != 0 || !reflect.DeepEqual(app.Settings, domain.DefaultSettings()) {
		t.Fatal("new app has unexpected selection, sessions or settings")
	}
	if err := app.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	assertEmptyVault(t, app)
	state, found, err := s.Load()
	if err != nil || !found {
		t.Fatalf("initial vault: found=%v err=%v", found, err)
	}
	if len(state.Hosts)+len(state.Keys)+len(state.Snippets)+len(state.Known)+len(state.Ports) != 0 {
		t.Fatal("first launch persisted sample data")
	}
	restored := New()
	if err := restored.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	assertEmptyVault(t, restored)
}

func TestFirstLaunchCanOpenLocalTerminalWithoutSavingHost(t *testing.T) {
	app := New()
	defer app.CloseAll()
	vault, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := app.AttachStore(vault); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(app.View, 1000, 680)
	for _, text := range []string{
		"Saved hosts", "No saved hosts",
		"Saved VNC connections", "No VNC connections saved.",
		"Saved Proxmox VE connections", "No Proxmox connections saved.",
		"Saved database connections", "No database connections saved.",
	} {
		if !tt.HasText(text) {
			t.Fatalf("missing first-launch service text %q", text)
		}
	}
	if err := tt.Click("New Local Terminal"); err != nil {
		t.Fatal(err)
	}
	if len(app.Sessions) != 1 || !app.Sessions[0].Local || app.terminals[app.Active] == nil {
		t.Fatal("empty vault cannot open a local terminal")
	}
	assertEmptyVault(t, app)
}

func TestFailedStoreLoadDoesNotAllowEmptyStateToOverwriteVault(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	original := []byte(`{"version":3,"hosts":[{"id":"edge-1","label":"Edge Gateway","hostname":"edge-01.example.net","username":"ops","port":22,"group":"Production","protocol":"ssh"}]}`)
	if err := os.WriteFile(s.Path(), original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(s.Path()+".before-demo-cleanup", 0o700); err != nil {
		t.Fatal(err)
	}
	app := New()
	if err := app.AttachStore(s); err == nil {
		t.Fatal("migration unexpectedly succeeded without a backup")
	}
	if app.store != nil {
		t.Fatal("failed load enabled persistence")
	}
	if err := app.persist(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(s.Path())
	if err != nil || !bytes.Equal(got, original) {
		t.Fatal("failed startup overwrote the user's original vault")
	}
}
