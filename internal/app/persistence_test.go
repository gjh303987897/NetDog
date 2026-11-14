package app

import (
	"path/filepath"
	"testing"

	"netcatty/internal/domain"
	"netcatty/internal/store"
)

func TestAttachStoreRestoresAndSaves(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "native"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(store.State{Section: string(SectionSettings), Selected: "build-1", Hosts: New().Hosts}); err != nil {
		t.Fatal(err)
	}

	app := New()
	if err := app.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	if app.Section != SectionSettings || app.Selected != "build-1" {
		t.Fatalf("section=%q selected=%q", app.Section, app.Selected)
	}
	app.Section = SectionHosts
	if err := app.persist(); err != nil {
		t.Fatal(err)
	}
	state, _, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if state.Section != string(SectionHosts) {
		t.Fatalf("persisted section = %q", state.Section)
	}
}

func TestSettingsPersist(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	app := New()
	if err := app.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	app.Settings.ThemeMode = domain.ThemeDark
	app.Settings.TerminalFontSize = 18
	if err := app.persist(); err != nil {
		t.Fatal(err)
	}

	restored := New()
	if err := restored.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	if restored.Settings.ThemeMode != domain.ThemeDark || restored.Settings.TerminalFontSize != 18 {
		t.Fatalf("settings = %+v", restored.Settings)
	}
}
