package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
)

func TestHostSearchAndOpenSession(t *testing.T) {
	app := New()
	tt := ui.NewTester(app.View, 1000, 680)

	if err := tt.Click("Search hosts"); err != nil {
		t.Fatal(err)
	}
	tt.Type("database")
	if app.Query != "database" {
		t.Fatalf("query = %q", app.Query)
	}
	if tt.HasText("Edge Gateway") {
		t.Fatal("filtered host is still visible")
	}
	if err := tt.Click("Primary Database"); err != nil {
		t.Fatal(err)
	}
	if len(app.Sessions) != 1 {
		t.Fatalf("sessions = %d, want 1", len(app.Sessions))
	}
	if app.Active != app.Sessions[0].ID {
		t.Fatal("opened session was not activated")
	}
}

func TestCloseSessionSelectsNeighbor(t *testing.T) {
	app := New()
	app.OpenHost(app.Hosts[0])
	app.OpenHost(app.Hosts[1])
	first := app.Sessions[0].ID
	second := app.Sessions[1].ID

	tt := ui.NewTester(app.View, 1000, 680)
	if err := tt.Click("Close Build Runner"); err != nil {
		t.Fatal(err)
	}
	if len(app.Sessions) != 1 || app.Active != first || app.Sessions[0].ID == second {
		t.Fatalf("sessions=%v active=%q", app.Sessions, app.Active)
	}
}

func TestSidebarNavigation(t *testing.T) {
	app := New()
	tt := ui.NewTester(app.View, 1000, 680)
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if app.Section != SectionSettings || !tt.HasText("Application behavior") {
		t.Fatalf("section = %q", app.Section)
	}
}

func TestHostEditorAddAndDelete(t *testing.T) {
	app := New()
	tt := ui.NewTester(app.View, 1000, 680)
	if err := tt.Click("Add host"); err != nil {
		t.Fatal(err)
	}
	if !app.hostEditor {
		t.Fatal("host editor did not open")
	}
	app.hostDraft.Label = "Test Host"
	app.hostDraft.Hostname = "test.example.net"
	if err := app.SaveHostEditor(); err != nil {
		t.Fatal(err)
	}
	if app.hostEditor || len(app.Hosts) != 6 {
		t.Fatalf("hostEditor=%v hosts=%d", app.hostEditor, len(app.Hosts))
	}
	app.DeleteHost(app.Selected)
	if len(app.Hosts) != 5 || app.Selected != "" {
		t.Fatalf("hosts=%d selected=%q", len(app.Hosts), app.Selected)
	}
}

func TestVaultSectionsAddAndDelete(t *testing.T) {
	app := New()
	tt := ui.NewTester(app.View, 1000, 680)
	if err := tt.Click("Keychain"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Add key"); err != nil {
		t.Fatal(err)
	}
	if !app.keyEditor {
		t.Fatal("key editor did not open")
	}
	if err := app.SaveKeyEditor(); err != nil {
		t.Fatal(err)
	}
	if len(app.Keys) != 2 {
		t.Fatalf("keys = %d", len(app.Keys))
	}
	tt.Frame()
	if err := tt.Click("Delete New key"); err != nil {
		t.Fatal(err)
	}
	if len(app.Keys) != 1 {
		t.Fatalf("keys = %d", len(app.Keys))
	}
	if err := tt.Click("Snippets"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Add snippet"); err != nil {
		t.Fatal(err)
	}
	if len(app.Snippets) != 3 {
		t.Fatalf("snippets = %d", len(app.Snippets))
	}
}

func TestPortForwardEditor(t *testing.T) {
	app := New()
	app.Section = SectionPorts
	app.BeginNewPortForward()
	app.portDraft.Label = "Web"
	app.portDraft.LocalPort = 18080
	app.portDraft.RemoteHost = "127.0.0.1"
	app.portDraft.RemotePort = 80
	if err := app.SavePortEditor(); err != nil {
		t.Fatal(err)
	}
	if app.portEditor || len(app.Ports) != 2 {
		t.Fatalf("portEditor=%v ports=%d", app.portEditor, len(app.Ports))
	}
	app.DeletePortForward(app.Ports[1].ID)
	if len(app.Ports) != 1 {
		t.Fatalf("ports = %d", len(app.Ports))
	}
}

func TestSplitSessionAndCollapse(t *testing.T) {
	app := New()
	app.OpenLocalTerminal()
	defer app.CloseAll()
	root := app.Sessions[0].ID
	app.SplitSession(root, domain.SplitVertical)
	if len(app.Sessions) != 2 || app.Active == root {
		t.Fatalf("sessions=%d active=%q", len(app.Sessions), app.Active)
	}
	child := app.Active
	app.CloseSession(child)
	if len(app.Sessions) != 1 || app.Active != root {
		t.Fatalf("sessions=%d active=%q", len(app.Sessions), app.Active)
	}
	if app.splitTrees[root] != nil {
		t.Fatal("split tree was not collapsed")
	}
}
