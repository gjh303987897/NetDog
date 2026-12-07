package app

import (
	"database/sql"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/store"
	"netdog/internal/testutil/sshtest"
)

func TestServiceSectionsCollapseAndReopenForSearch(t *testing.T) {
	for _, platform := range []string{"desktop", "android"} {
		t.Run(platform, func(t *testing.T) {
			dir := t.TempDir()
			vault, err := store.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			host := domain.Host{ID: "edge", Label: "Edge gateway", Hostname: "edge.example", Protocol: domain.ProtocolSSH}
			vnc := domain.Host{ID: "screen", Label: "Lab display", Hostname: "screen.example", Protocol: domain.ProtocolVNC}
			settings := domain.DefaultSettings()
			settings.Language = domain.LanguageEnglish
			if err := vault.Save(store.State{Settings: settings, Hosts: []domain.Host{host, vnc}}); err != nil {
				t.Fatal(err)
			}
			if err := vault.SaveRecentConnections(domain.RecentConnections{hostConnectionRef(host)}); err != nil {
				t.Fatal(err)
			}
			open := func() *ui.Tester {
				t.Helper()
				vault, err := store.Open(dir)
				if err != nil {
					t.Fatal(err)
				}
				app := New()
				t.Cleanup(app.CloseAll)
				width := 1280
				if platform == "android" {
					width = 390
					app.MobileWindowOptions(platform)
				}
				if err := app.AttachStore(vault); err != nil {
					t.Fatal(err)
				}
				tt := ui.NewTester(app.View, width, 900)
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				return tt
			}
			tt := open()
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			check := func(label string, expanded bool) {
				t.Helper()
				node, ok := tt.AccessByRole(ui.RoleButton, label)
				if !ok || node.Expanded != expanded {
					t.Fatalf("%s expanded = %v, found = %v, want expanded = %v", label, node.Expanded, ok, expanded)
				}
			}
			sections := []string{"Recent connections", "Saved hosts", "Saved VNC connections", "Saved Proxmox VE connections", "Saved database connections"}
			for _, section := range sections {
				check(section, true)
				click(section)
				check(section, false)
			}
			if tt.HasText(host.Label) || tt.HasText(vnc.Label) || tt.HasText("No database connections saved.") {
				t.Fatal("collapsed service sections still show their contents")
			}
			tt = open()
			for _, section := range sections {
				check(section, false)
			}
			click("Search services")
			tt.Type("edge")
			check("Recent connections", true)
			check("Saved hosts", true)
			check("Saved VNC connections", false)
			if !tt.HasText(host.Label) || tt.HasText(vnc.Label) {
				t.Fatal("search did not reveal matching connections")
			}
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Key(0, ui.KeyBackspace)
			check("Recent connections", false)
			check("Saved hosts", false)
			click("Saved VNC connections")
			check("Saved VNC connections", true)
			if !tt.HasText(vnc.Label) || tt.HasText(host.Label) {
				t.Fatal("opening VNC did not remain independent")
			}
			click("Manage hosts")
			if !tt.HasText("Known Hosts") {
				t.Fatal("Manage hosts did not work while Saved hosts was collapsed")
			}
		})
	}
}

func TestServicesOpensSavedProxmoxAndDatabase(t *testing.T) {
	proxmox := startProxmoxTestAPI(t)
	path := filepath.Join(t.TempDir(), "overview.db")
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("CREATE TABLE overview_records(id INTEGER PRIMARY KEY)"); err != nil {
		_ = raw.Close()
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	db := domain.DatabaseConnection{ID: proxmox.ID, Name: "Local records", Engine: domain.SQLite, File: path}
	ssh := sshtest.Start(t, "Edge Gateway", nil)
	for _, layout := range []struct {
		name, platform string
		width, height  int
	}{
		{"desktop", "", 860, 560},
		{"phone", "android", 390, 760},
		{"tablet", "ios", 1024, 768},
	} {
		t.Run(layout.name, func(t *testing.T) {
			vault, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := vault.SaveProxmoxConnections([]domain.ProxmoxConnection{proxmox}); err != nil {
				t.Fatal(err)
			}
			if err := vault.SaveDatabaseConnections([]domain.DatabaseConnection{db}); err != nil {
				t.Fatal(err)
			}
			a := New()
			t.Cleanup(a.CloseAll)
			if layout.platform != "" {
				a.MobileWindowOptions(layout.platform)
			}
			wide := layout.platform == "ios"
			host := ssh.Host
			address, _ := startDesktopTestServer(t, nil)
			hostname, port, err := net.SplitHostPort(address)
			if err != nil {
				t.Fatal(err)
			}
			vncPort, err := strconv.Atoi(port)
			if err != nil {
				t.Fatal(err)
			}
			vnc := domain.Host{ID: "screen", Label: "Lab display", Hostname: hostname, Port: vncPort, Protocol: domain.ProtocolVNC}
			settings := domain.DefaultSettings()
			settings.VerifyHostKeys = false
			settings.RestoreSessions = false
			if err := vault.Save(store.State{Section: string(SectionKnownHosts), Hosts: []domain.Host{host, vnc}, Settings: settings}); err != nil {
				t.Fatal(err)
			}
			if err := a.AttachStore(vault); err != nil {
				t.Fatal(err)
			}
			tt := ui.NewTester(a.View, layout.width, layout.height)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			savedHostCard := func(view *ui.Tester) (ui.Rect, bool) {
				heading, ok := view.Find("Saved hosts")
				if ok {
					for _, node := range view.AccessAll() {
						if node.Role == ui.RoleButton && node.Name == host.Label && !node.Offscreen &&
							node.Bounds.X >= heading.X && node.Bounds.Y > heading.Y {
							return node.Bounds, true
						}
					}
				}
				return ui.Rect{}, false
			}
			if _, found := savedHostCard(tt); !found || !tt.HasText("Saved Proxmox VE connections") || !tt.HasText("Saved database connections") {
				t.Fatal("saved hosts or other services are missing from the startup page")
			}
			if !tt.HasText("Recent connections") || !tt.HasText("No recent connections.") {
				t.Fatal("new installations should show the empty history section")
			}
			if !wide {
				click("Manage hosts")
				if !tt.HasText(host.Label) || tt.HasText(proxmox.Name) || tt.HasText(db.Name) || tt.HasText("Saved VNC connections") {
					t.Fatal("Manage hosts did not open the Hosts page")
				}
				click("Services")
			} else if hosts, ok := tt.Find(host.Label); !ok || hosts.X+hosts.W > 264 {
				t.Fatal("iPad should keep its saved hosts in the sidebar")
			}
			click(proxmox.Name)
			waitSSHState(t, a, func() bool {
				pve := a.proxmox.sessions[a.Active]
				return pve != nil && pve.client != nil
			})
			tt.Frame()
			click("Services")
			click("Search services")
			tt.Type("SQLite")
			if !tt.HasText("Saved Proxmox VE connections") || !tt.HasText("No matching connections.") ||
				!tt.HasText(db.Name) || a.serviceQuery != "SQLite" {
				t.Fatal("service search did not keep group headings and filter by database engine")
			}
			if _, found := savedHostCard(tt); found {
				t.Fatal("service search still showed a host that does not match")
			}
			click(db.Name)
			waitSSHState(t, a, func() bool {
				database := a.database.sessions[a.Active]
				return database != nil && database.client != nil
			})
			tt.Frame()
			if len(a.Sessions) != 2 || !tt.HasText("overview_records") {
				t.Fatal("saved database did not open in its own session tab")
			}

			reopened := New()
			t.Cleanup(reopened.CloseAll)
			if layout.platform != "" {
				reopened.MobileWindowOptions(layout.platform)
			}
			if err := reopened.AttachStore(vault); err != nil {
				t.Fatal(err)
			}
			want := domain.RecentConnections{databaseConnectionRef(db.ID), proxmoxConnectionRef(proxmox.ID)}
			if !slices.Equal(reopened.recent.history, want) {
				t.Fatalf("reopened history = %v, want %v", reopened.recent.history, want)
			}
			restarted := ui.NewTester(reopened.View, layout.width, layout.height)
			title, titleFound := restarted.Find("Recent connections")
			recentDB, dbFound := restarted.Find(db.Name)
			recentPVE, pveFound := restarted.Find(proxmox.Name)
			saved, savedFound := restarted.Find("Saved VNC connections")
			inOrder := recentDB.Y == recentPVE.Y && recentDB.X+recentDB.W < recentPVE.X
			if layout.platform == "android" {
				inOrder = recentDB.Y+recentDB.H < recentPVE.Y && recentDB.X == recentPVE.X
			}
			if !titleFound || !dbFound || !pveFound || !savedFound || !inOrder || title.Y >= recentDB.Y || recentPVE.Y >= saved.Y {
				t.Fatalf("recent cards did not fit the layout in order: first=%+v and second=%+v", recentDB, recentPVE)
			}
			if err := restarted.Click(proxmox.Name); err != nil {
				t.Fatal(err)
			}
			waitSSHState(t, reopened, func() bool {
				pve := reopened.proxmox.sessions[reopened.Active]
				return pve != nil && pve.client != nil
			})
			want[0], want[1] = want[1], want[0]
			if !slices.Equal(reopened.recent.history, want) {
				t.Fatalf("reopening from the list did not move the service to the top: %v", reopened.recent.history)
			}
			if err := restarted.Click("Services"); err != nil {
				t.Fatal(err)
			}
			card, found := savedHostCard(restarted)
			if !found {
				t.Fatal("saved host is missing from Services after opening other connections")
			}
			restarted.ClickAt(card.X+card.W/2, card.Y+card.H/2)
			waitSSHState(t, reopened, func() bool {
				tab, _ := reopened.session(reopened.Active)
				return tab.HostID == host.ID && tab.Status == domain.SessionConnected
			})
			reopened.OpenHost(vnc)
			waitSSHState(t, reopened, func() bool {
				tab, _ := reopened.session(reopened.Active)
				return tab.HostID == vnc.ID && tab.Status == domain.SessionConnected
			})
			reopened.openLocalSQLiteFile(path)
			waitSSHState(t, reopened, func() bool {
				tab, _ := reopened.session(reopened.Active)
				return tab.Status == domain.SessionConnected
			})
			want = append(domain.RecentConnections{
				{Kind: domain.SQLiteFileConnection, ID: path}, hostConnectionRef(vnc), hostConnectionRef(host),
			}, want...)
			mixed := New()
			t.Cleanup(mixed.CloseAll)
			if layout.platform != "" {
				mixed.MobileWindowOptions(layout.platform)
			}
			if err := mixed.AttachStore(vault); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(mixed.recent.history, want) {
				t.Fatalf("mixed recent history = %v, want %v", mixed.recent.history, want)
			}
			mixedUI := ui.NewTester(mixed.View, layout.width, layout.height)
			heading, _ := mixedUI.Find("Recent connections")
			previous := heading
			for _, label := range []string{filepath.Base(path), vnc.Label, host.Label, proxmox.Name, db.Name} {
				card, found := mixedUI.Find(label)
				// The iPad keeps saved SSH hosts in the sidebar as well.
				if wide && label == host.Label && card.X < 264 {
					continue
				}
				if !found || card.Y < previous.Y || card.Y == previous.Y && card.X <= previous.X {
					t.Fatalf("recent card %q is missing or out of order: %v after %v", label, card, previous)
				}
				previous = card
			}
			if err := mixedUI.Click(filepath.Base(path)); err != nil {
				t.Fatal(err)
			}
			waitSSHState(t, mixed, func() bool {
				session := mixed.database.sessions[mixed.Active]
				return session != nil && session.client != nil && session.config.File == path
			})
		})
	}
}
