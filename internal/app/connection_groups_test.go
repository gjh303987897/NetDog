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
			if _, ok := tt.Find("Group connections…"); ok {
				t.Fatal("services should not show a bulk grouping button")
			}
			if a.mobile != nil {
				a.showMobilePage(mobileHosts)
			} else {
				a.Section = SectionKnownHosts
			}
			tt.Frame()
			selectHostGroup := func() {
				t.Helper()
				click("Edit groups…")
				click("Group name")
				tt.Type("Data center")
				click(host.Label)
				click("Apply group")
				if !tt.HasText("From Lab to Data center") || a.connectionGroups.Name(hostConnectionRef(host), host.Group) != "Lab" {
					t.Fatal("moving the imported host should show a confirmation before writing")
				}
			}
			selectHostGroup()
			click("Cancel")
			if len(a.connectionGroups.ConnectionGroups) != 0 || a.connectionGroupEdit != nil {
				t.Fatal("cancel did not preserve all memberships")
			}
			selectHostGroup()
			click("Confirm move")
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
				if tc.section != SectionKnownHosts {
					click(connectionGroupTitle(tc.section))
					click("Choose existing group")
					click("Data center")
					click(tc.label)
					click("Apply group")
				}
				if !tt.HasText("Data center") || !tt.HasText(tc.label) {
					t.Fatalf("%s does not show its grouped connection %q", tc.section, tc.label)
				}
				if tc.section == SectionKnownHosts {
					if a.mobile == nil {
						edit, editOK := tt.Find("Edit groups…")
						local, localOK := tt.Find("New Local Terminal")
						if !editOK || !localOK || edit.Y+edit.H/2 != local.Y+local.H/2 || edit.X < local.X+local.W {
							t.Fatalf("group button should sit beside the local terminal button: edit=%+v local=%+v", edit, local)
						}
					}
					click("Edit groups…")
					if a.connectionGroupEdit == nil || a.connectionGroupEdit.section != SectionKnownHosts {
						t.Fatal("the host group button did not open the host group dialog")
					}
					click("Cancel")
				}
			}
			if a.mobile != nil {
				a.showMobilePage(mobileServices)
			} else {
				a.Section = SectionServices
			}
			tt.Frame()
			if !tt.HasText("Data center") || len(a.connectionGroups.ConnectionGroups) != 4 {
				t.Fatal("the shared group is missing from the services page")
			}
			click("Search services")
			tt.Type("data center")
			for _, label := range []string{host.Label, vnc.Label, pve.Name, db.Name} {
				if !tt.HasText(label) {
					t.Fatalf("group search hid %q", label)
				}
			}
			a.Section = SectionDatabase
			tt.Frame()
			click("Actions for database " + db.Name)
			click("Change group…")
			click("Choose existing group")
			click("Data center")
			click("Apply group")
			if a.connectionGroupEdit != nil {
				t.Fatal("reselecting the same group should not ask for confirmation")
			}
			click("Actions for database " + db.Name)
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

func TestConnectionGroupManagementAcrossViews(t *testing.T) {
	for _, platform := range []string{"desktop", "android"} {
		t.Run(platform, func(t *testing.T) {
			s, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			host := domain.Host{ID: "edge", Label: "SSH gateway", Hostname: "example.net", Protocol: domain.ProtocolSSH, Group: "Lab"}
			vnc := domain.Host{ID: "screen", Label: "VNC console", Hostname: "example.net", Protocol: domain.ProtocolVNC, Group: "Lab"}
			telnet := domain.Host{ID: "console", Label: "Serial gateway", Hostname: "example.net", Protocol: domain.ProtocolTelnet, Group: "Lab"}
			pve := domain.ProxmoxConnection{ID: "edge", Name: "PVE cluster", Endpoint: "https://pve.example.net:8006"}
			db := domain.DatabaseConnection{ID: "edge", Name: "Database records", Engine: domain.SQLite, File: "records.db"}
			if err := s.Save(store.State{Hosts: []domain.Host{host, vnc, telnet}}); err != nil {
				t.Fatal(err)
			}
			if err := s.SaveProxmoxConnections([]domain.ProxmoxConnection{pve}); err != nil {
				t.Fatal(err)
			}
			if err := s.SaveDatabaseConnections([]domain.DatabaseConnection{db}); err != nil {
				t.Fatal(err)
			}
			if err := s.SaveConnectionGroups(domain.ConnectionGroupState{ConnectionGroups: domain.ConnectionGroups{
				proxmoxConnectionRef(pve.ID).Key(): "Lab", databaseConnectionRef(db.ID).Key(): "Production",
			}}); err != nil {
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
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			replaceText := func(label, value string) {
				t.Helper()
				click(label)
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Key(0, ui.KeyBackspace)
				if value != "" {
					tt.Type(value)
				}
			}
			visible := func(label string, expected bool) {
				t.Helper()
				if found := tt.HasText(label); found != expected {
					t.Fatalf("%q visible = %t, want %t", label, found, expected)
				}
			}
			checkSearch := func(searchLabel, group, connection string) {
				t.Helper()
				visible(connection, false)
				replaceText(searchLabel, group)
				visible(connection, true)
				replaceText(searchLabel, "")
				visible(connection, false)
			}
			click("Lab")
			checkSearch("Search services", "LAB", host.Label)
			click("Production")
			checkSearch("Search services", "Production", db.Name)
			for _, page := range []struct {
				section                   Section
				search, group, connection string
			}{
				{SectionKnownHosts, "Search hosts", "Lab", host.Label},
				{SectionVNC, "Search hosts", "Lab", vnc.Label},
				{SectionProxmox, "Search saved connections", "Lab", pve.Name},
				{SectionDatabase, "Search saved connections", "Production", db.Name},
			} {
				if a.mobile != nil && page.section == SectionKnownHosts {
					a.showMobilePage(mobileHosts)
				} else {
					a.Section = page.section
				}
				tt.Frame()
				checkSearch(page.search, page.group, page.connection)
			}
			if a.mobile == nil {
				a.Sessions = []domain.Session{{ID: "shell", Title: "Test shell", Status: domain.SessionConnected, Local: true}}
				extensionTerminal(t, a, "shell")
				a.SelectSession("shell")
				tt.Frame()
				tt.Advance(sidebarLayoutDuration)
				checkSearch("Search hosts", "Lab", host.Label)
				click("Lab")
				visible(host.Label, true)
				click("Lab")
				visible(host.Label, false)
			}
			if a.mobile != nil {
				a.showMobilePage(mobileServices)
			} else {
				a.Section = SectionServices
			}
			tt.Frame()
			rename := func(group, target string) {
				t.Helper()
				click("Actions for group " + group)
				click("Rename group…")
				replaceText("Group name", target)
				click("Save")
			}
			rename("Lab", "production")
			visible("Production already exists. Move all 4 connections from Lab into it?", true)
			click("Choose another name")
			replaceText("Group name", "Office")
			click("Save")
			visible("Office", true)
			visible(host.Label, false)
			if a.connectionGroups.Name(hostConnectionRef(telnet), telnet.Group) != "Office" {
				t.Fatal("renaming did not update a member hidden on mobile")
			}
			// Use opposite expansion states to verify the destination wins.
			click("Office")
			rename("Office", "Production")
			click("Confirm merge")
			if a.connectionGroupAdmin != nil || a.connectionGroups.Name(proxmoxConnectionRef(pve.ID), "") != "Production" ||
				!a.connectionGroups.Collapsed["production"] {
				t.Fatalf("merging did not reassign the PVE connection and keep the target collapsed: %+v, dialog=%+v", a.connectionGroups, a.connectionGroupAdmin)
			}
			visible(host.Label, true)
			tt.Advance(groupMoveRevealDuration)
			visible(host.Label, false)
			reopened := New()
			t.Cleanup(reopened.CloseAll)
			if err := reopened.AttachStore(s); err != nil {
				t.Fatal(err)
			}
			restarted := ui.NewTester(reopened.View, 1000, 720)
			if !restarted.HasText("Production") || restarted.HasText(host.Label) || restarted.HasText(db.Name) {
				t.Fatal("restart did not restore the merged group's collapsed state")
			}
			disband := func() {
				t.Helper()
				click("Actions for group Production")
				click("Disband group…")
				visible("Move all 5 connections in Production to Ungrouped?", true)
			}
			disband()
			click("Cancel")
			visible("Production", true)
			disband()
			click("Confirm disband")
			visible("Production", false)
			visible(db.Name, true)
			visible(pve.Name, true)
			if a.connectionGroups.Name(hostConnectionRef(host), host.Group) != "" || len(a.connectionGroups.Collapsed) != 0 {
				t.Fatal("disband did not clear the host's imported group or the group's saved layout")
			}
		})
	}
}
