package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

func TestConnectionListSearchWithHiddenSidebar(t *testing.T) {
	a := New()
	a.Section = SectionKnownHosts
	a.Hosts = []domain.Host{
		{ID: "deploy", Label: "Deploy host", Hostname: "deploy.example.net", Protocol: domain.ProtocolSSH},
		{ID: "backup", Label: "Backup host", Hostname: "backup.example.net", Protocol: domain.ProtocolSSH},
		{ID: "build", Label: "Build display", Hostname: "build.example.net", Protocol: domain.ProtocolVNC},
		{ID: "office", Label: "Office display", Hostname: "office.example.net", Protocol: domain.ProtocolVNC},
	}
	tt := ui.NewTester(a.View, 1000, 720)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(a.T(label)); err != nil {
			t.Fatal(err)
		}
	}
	card := func(label string, visible bool) {
		t.Helper()
		if _, found := tt.Find(label); found != visible {
			t.Errorf("%s: %q visible = %t, want %t", a.Section, label, found, visible)
		}
	}
	click("Hide sidebar")
	if !a.Settings.SidebarHidden {
		t.Fatal("sidebar did not hide")
	}
	click("Search hosts")
	tt.Type("Deploy")
	card("Deploy host", true)
	card("Backup host", false)

	a.Section = SectionVNC
	tt.Frame()
	card("Build display", true)
	card("Office display", true)
	click("Search hosts")
	tt.Type("Build")
	card("Build display", true)
	card("Office display", false)
	tt.Key(0, ui.KeyEscape)
	card("Office display", true)

	a.Section = SectionKnownHosts
	tt.Frame()
	card("Backup host", false)
	click("Search hosts")
	tt.Key(0, ui.KeyEscape)
	card("Backup host", true)
}
