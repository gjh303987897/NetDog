package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/store"
)

func TestHostSearchAndOpenSession(t *testing.T) {
	app := newTestApp()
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
			tt := ui.NewTester(terminalWorkspaceTestView(app, colors), 1000, 720)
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
	app := newTestApp()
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
	if tt.HasText("Storage") {
		t.Fatal("sidebar contains the removed storage workspace")
	}
	for _, heading := range []string{"Vault", "Application"} {
		if _, found := tt.Find(heading); found {
			t.Fatalf("sidebar still displays the group heading %q", heading)
		}
	}
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if app.Section != SectionSettings || !tt.HasText("Application behavior") {
		t.Fatalf("section = %q", app.Section)
	}
}

func TestManagementNavigationWithOpenSessions(t *testing.T) {
	for _, split := range []bool{false, true} {
		name := "terminal"
		if split {
			name = "split terminals"
		}
		t.Run(name, func(t *testing.T) {
			app := New()
			app.WindowOptions("linux")
			app.Sessions = []domain.Session{{ID: "root", Title: "Existing terminal", Status: domain.SessionConnecting}}
			app.Active = "root"
			if split {
				app.Sessions = append(app.Sessions, domain.Session{
					ID: "child", RootID: "root", Title: "Split terminal", Status: domain.SessionConnecting,
				})
				app.splitTrees["root"] = &domain.Pane{Direction: domain.SplitVertical, Percent: 50,
					Children: []*domain.Pane{{SessionID: "root"}, {SessionID: "child"}}}
			}
			count, layout := len(app.Sessions), app.splitTrees["root"]
			s, err := store.Open(filepath.Join(t.TempDir(), "state"))
			if err != nil {
				t.Fatal(err)
			}
			app.store = s
			tt := ui.NewTester(app.View, 1180, 900)
			for _, page := range []struct {
				label   string
				section Section
				content string
			}{
				{"Settings", SectionSettings, "Application behavior"},
				{"Keychain", SectionKeychain, "No saved keys."},
				{"Snippets", SectionSnippets, "No saved snippets."},
				{"Port Forwarding", SectionPorts, "No saved port forwards."},
				{"Hosts", SectionKnownHosts, "Known Hosts"},
				{"Services", SectionServices, "Saved VNC connections"},
			} {
				clickWorkspaceNavigation(t, tt, app, page.label)
				if app.Section != page.section || !tt.HasText(page.content) || tt.HasText("Connecting...") {
					t.Fatalf("%s did not replace the terminal workspace", page.label)
				}
				if len(app.Sessions) != count || app.Active != "root" || app.splitTrees["root"] != layout {
					t.Fatalf("%s changed the existing sessions or split layout", page.label)
				}
				if page.section == SectionSettings {
					before := app.Settings.VerifyHostKeys
					if err := tt.Click("Verify SSH host keys"); err != nil {
						t.Fatal(err)
					}
					if app.Settings.VerifyHostKeys == before {
						t.Fatal("settings controls are not interactive with open terminals")
					}
				}
				saved, _, err := s.Load()
				if err != nil || saved.Section != string(page.section) || len(saved.OpenTabs) != count {
					t.Fatalf("%s navigation not persisted with open tabs: %v", page.label, err)
				}
				if saved.Settings.VerifyHostKeys != app.Settings.VerifyHostKeys {
					t.Fatal("settings change was not persisted with open terminals")
				}
				if err := tt.Click("Existing terminal"); err != nil {
					t.Fatal(err)
				}
				if app.Section != SectionHosts || !tt.HasText("Connecting...") || tt.HasText(page.content) {
					t.Fatalf("terminal tab did not restore workspace after %s", page.label)
				}
			}
		})
	}
}

func TestHostEditorAddAndDelete(t *testing.T) {
	app := New()
	app.Settings.Language = domain.LanguageChinese
	app.Section = SectionSettings
	opts := app.WindowOptions("linux")
	tt := ui.NewTester(app.View, opts.MinWidth, opts.MinHeight)
	if _, ok := tt.Find("添加主机"); ok {
		t.Fatal("add host button is still in the sidebar")
	}
	clickWorkspaceNavigation(t, tt, app, "Hosts")
	if _, ok := tt.Find("添加主机密钥"); ok {
		t.Fatal("add host key button is still on the known hosts page")
	}
	app.sftpOpen = true
	if err := tt.Click("新建主机"); err != nil {
		t.Fatal(err)
	}
	if app.Section != SectionHosts || !app.hostEditor || !tt.HasText(app.T("Hostname")) {
		t.Fatal("host editor did not open from known hosts")
	}
	if !app.sftpOpen || len(app.Known) != 0 {
		t.Fatal("new host action changed the SFTP session or known hosts")
	}
	app.hostDraft.Label = "Test Host"
	app.hostDraft.Hostname = "test.example.net"
	if err := app.SaveHostEditor(); err != nil {
		t.Fatal(err)
	}
	if app.hostEditor || len(app.Hosts) != 1 {
		t.Fatalf("hostEditor=%v hosts=%d", app.hostEditor, len(app.Hosts))
	}
	app.DeleteHost(app.Selected)
	if len(app.Hosts) != 0 || app.Selected != "" {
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
	if len(app.Keys) != 1 {
		t.Fatalf("keys = %d", len(app.Keys))
	}
	tt.Frame()
	if err := tt.Click("Options for New key"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Delete New key"); err != nil {
		t.Fatal(err)
	}
	if len(app.Keys) != 0 {
		t.Fatalf("keys = %d", len(app.Keys))
	}
	if err := tt.Click("Snippets"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Add snippet"); err != nil {
		t.Fatal(err)
	}
	if len(app.Snippets) != 1 {
		t.Fatalf("snippets = %d", len(app.Snippets))
	}
	if err := tt.Click("Hide sidebar"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Search snippets"); err != nil {
		t.Fatal(err)
	}
	tt.Type("no such command")
	if tt.HasText("echo hello") || !tt.HasText("No matching results.") {
		t.Fatal("search did not filter snippets with the sidebar hidden")
	}
	tt.Key(0, ui.KeyEscape)
	if err := tt.Click("Options for New snippet"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Delete New snippet"); err != nil {
		t.Fatal(err)
	}
	if len(app.Snippets) != 0 {
		t.Fatal("snippet was not deleted from its card menu")
	}
}

func TestPortForwardEditor(t *testing.T) {
	app := newTestApp()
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
	tt := ui.NewTester(app.View, 1000, 680)
	if !tt.HasText("Local listener: 127.0.0.1:18080") || !tt.HasText("Remote target: 127.0.0.1:80") ||
		!tt.HasText("SSH host: Edge Gateway · ops@edge-01.example.net") {
		t.Fatal("the loopback forward does not show the SSH host and port mapping")
	}
	app.Ports[1].HostID = "missing"
	tt.Frame()
	if !tt.HasText("Saved SSH host unavailable") || tt.HasText("SSH host: Edge Gateway") {
		t.Fatal("the forward with a missing host still shows an SSH destination")
	}
	app.Ports[1].RemoteHost = "::1"
	app.Settings.Language = domain.LanguageChinese
	app.ApplyLanguage()
	tt.Frame()
	if !tt.HasText("本机监听：127.0.0.1:18080") || !tt.HasText("远端目标：[::1]:80") {
		t.Fatal("the translated card does not distinguish the local listener from the IPv6 target")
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
