package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/store"
)

func TestConnectionGroupsAcrossServices(t *testing.T) {
	for _, platform := range []string{"desktop", "android"} {
		t.Run(platform, func(t *testing.T) {
			s, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			host := domain.Host{ID: "edge", Label: "SSH gateway", Hostname: "example.net", Protocol: domain.ProtocolSSH, Group: "Lab"}
			vnc := domain.Host{ID: "screen", Label: "VNC console", Hostname: "example.net", Protocol: domain.ProtocolVNC}
			db := domain.DatabaseConnection{ID: host.ID, Name: "Database records", Engine: domain.SQLite, File: "records.db"}
			pve := domain.ProxmoxConnection{ID: host.ID, Name: "PVE cluster", Endpoint: "https://pve.example.net:8006"}
			if err := s.Save(store.State{Hosts: []domain.Host{host, vnc}}); err != nil {
				t.Fatal(err)
			}
			if err := s.SaveDatabaseConnections([]domain.DatabaseConnection{db}); err != nil {
				t.Fatal(err)
			}
			if err := s.SaveProxmoxConnections([]domain.ProxmoxConnection{pve}); err != nil {
				t.Fatal(err)
			}
			a := New()
			t.Cleanup(a.CloseAll)
			width, height := 1000, 720
			if platform != "desktop" {
				a.MobileWindowOptions(platform)
				width, height = 390, 760
			}
			if err := a.AttachStore(s); err != nil {
				t.Fatal(err)
			}
			tt := ui.NewTester(a.View, width, height)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			selectGroup := func() {
				t.Helper()
				click("Group connections…")
				click("Group name")
				tt.Type("Data center")
				for _, label := range []string{host.Label, vnc.Label, pve.Name, db.Name} {
					click(label)
				}
				if !tt.HasText("Selected connections: 4") {
					t.Fatal("batch selection did not include all four connections")
				}
				click("Apply group")
				if !tt.HasText("From Lab to Data center") || a.connectionGroups.Name(hostConnectionRef(host), host.Group) != "Lab" {
					t.Fatal("moving the imported host should show a confirmation before writing")
				}
			}
			selectGroup()
			click("Cancel")
			if len(a.connectionGroups) != 0 || a.connectionGroupEdit != nil {
				t.Fatal("cancel did not preserve all memberships")
			}
			selectGroup()
			click("Confirm move")
			if !tt.HasText("Data center") || len(a.connectionGroups) != 4 {
				t.Fatal("confirmed batch is missing from the services page")
			}
			click("Search services")
			tt.Type("data center")
			for _, label := range []string{host.Label, vnc.Label, pve.Name, db.Name} {
				if !tt.HasText(label) {
					t.Fatalf("group search hid %q", label)
				}
			}
			for _, tc := range []struct {
				section Section
				label   string
			}{
				{SectionKnownHosts, host.Label}, {SectionVNC, vnc.Label}, {SectionProxmox, pve.Name}, {SectionDatabase, db.Name},
			} {
				if tc.section == SectionKnownHosts && a.mobile != nil {
					a.showMobilePage(mobileHosts)
				} else {
					a.Section = tc.section
				}
				tt.Frame()
				if !tt.HasText("Data center") || !tt.HasText(tc.label) {
					t.Fatalf("%s does not show its grouped connection %q", tc.section, tc.label)
				}
			}
			click("Change group…")
			click("Choose existing group")
			click("Data center")
			click("Apply group")
			if a.connectionGroupEdit != nil {
				t.Fatal("reselecting the same group should not ask for confirmation")
			}
			click("Change group…")
			click("Move to Ungrouped")
			click("Apply group")
			if !tt.HasText("From Data center to Ungrouped") {
				t.Fatal("ungrouping did not show the previous group")
			}
			click("Confirm move")
			if tt.HasText("Data center") || !tt.HasText(db.Name) || a.connectionGroups.Name(proxmoxConnectionRef(pve.ID), "") != "Data center" {
				t.Fatal("ungrouping a database changed an unrelated connection or hid the database")
			}

			reopened := New()
			t.Cleanup(reopened.CloseAll)
			reopened.MobileWindowOptions("ios")
			if err := reopened.AttachStore(s); err != nil {
				t.Fatal(err)
			}
			ipad := ui.NewTester(reopened.View, 1024, 768)
			if !ipad.HasText("Data center") || !ipad.HasText(vnc.Label) || !ipad.HasText(pve.Name) ||
				reopened.connectionGroups.Name(databaseConnectionRef(db.ID), "") != "" {
				t.Fatal("iPad startup did not render the saved group or restore the ungrouped database")
			}
		})
	}
}
