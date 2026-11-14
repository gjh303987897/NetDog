package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	"netcatty/internal/store"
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

func TestSplitDividerResizesAndPersists(t *testing.T) {
	for _, direction := range []domain.SplitDirection{domain.SplitVertical, domain.SplitHorizontal} {
		t.Run(string(direction), func(t *testing.T) {
			app := New()
			app.Sessions = []domain.Session{
				{ID: "a", Title: "Left", Status: domain.SessionConnecting},
				{ID: "b", Title: "Right", RootID: "a", Status: domain.SessionConnecting},
			}
			app.Active = "a"
			pane := &domain.Pane{Direction: direction, Percent: 50, Children: []*domain.Pane{{SessionID: "a"}, {SessionID: "b"}}}
			app.splitTrees["a"] = pane
			s, err := store.Open(filepath.Join(t.TempDir(), "state"))
			if err != nil {
				t.Fatal(err)
			}
			app.store = s
			_, colors := app.appearance(false)
			tt := ui.NewTester(func(c *ui.Context) { app.paneView(c, pane, colors) }, 800, 600)
			r, ok := tt.Find("Divider")
			if !ok {
				t.Fatal("native split divider is missing")
			}
			x, y := r.X+r.W/2, r.Y+r.H/2
			dx, dy, key := float32(100), float32(0), ui.KeyRight
			if direction == domain.SplitHorizontal {
				dx, dy, key = 0, 100, ui.KeyDown
			}
			tt.Press(x, y)
			tt.Move(x+dx, y+dy)
			tt.Release(x+dx, y+dy)
			if pane.Percent <= 55 {
				t.Fatalf("drag did not resize the pane: %v", pane.Percent)
			}
			dragged := pane.Percent
			tt.Key(0, key)
			if pane.Percent <= dragged {
				t.Fatalf("keyboard did not resize the pane: %v", pane.Percent)
			}
			loaded, _, err := s.Load()
			if err != nil {
				t.Fatal(err)
			}
			if loaded.Layouts["a"].Percent != pane.Percent {
				t.Fatalf("saved=%v current=%v", loaded.Layouts["a"].Percent, pane.Percent)
			}
			percent := pane.Percent
			tt.SetSize(1000, 700)
			if pane.Percent != percent {
				t.Fatal("resizing the window changed the saved proportion")
			}
		})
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
