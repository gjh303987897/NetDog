package app

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/store"
)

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
			host := domain.Host{ID: "edge", Label: "Edge Gateway", Hostname: "example.net", Protocol: domain.ProtocolSSH}
			if err := vault.Save(store.State{Section: string(SectionKnownHosts), Hosts: []domain.Host{host}}); err != nil {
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
			if !tt.HasText("Saved Proxmox VE connections") || !tt.HasText("Saved database connections") || tt.HasText(host.Label) != wide {
				t.Fatal("saved services are missing from the startup page or SSH hosts are mixed in")
			}
			if !wide {
				click("Hosts")
				if !tt.HasText(host.Label) || tt.HasText(proxmox.Name) || tt.HasText(db.Name) || tt.HasText("Saved VNC connections") {
					t.Fatal("Hosts did not show saved hosts separately from services")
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
			click(db.Name)
			waitSSHState(t, a, func() bool {
				database := a.database.sessions[a.Active]
				return database != nil && database.client != nil
			})
			tt.Frame()
			if len(a.Sessions) != 2 || !tt.HasText("overview_records") {
				t.Fatal("saved database did not open in its own session tab")
			}
		})
	}
}
