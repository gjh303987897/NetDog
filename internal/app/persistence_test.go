package app

import (
	"path/filepath"
	"testing"

	"netdog/internal/domain"
	"netdog/internal/store"
)

func TestAttachStoreRestoresAndSaves(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "native"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(store.State{Section: string(SectionSettings), Selected: "build-1", Hosts: newTestApp().Hosts}); err != nil {
		t.Fatal(err)
	}

	app := New()
	if err := app.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	if app.Section != SectionServices || app.Selected != "build-1" {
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

func TestAttachStoreOpensServicesFromLegacyStoragePage(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(store.State{Section: "storage"}); err != nil {
		t.Fatal(err)
	}

	app := New()
	t.Cleanup(app.CloseAll)
	if err := app.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	if app.Section != SectionServices {
		t.Fatalf("startup section = %q, want %q", app.Section, SectionServices)
	}
	state, _, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if state.Section != string(SectionServices) {
		t.Fatalf("persisted section = %q, want %q", state.Section, SectionServices)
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

func TestSplitLayoutPersists(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	hosts := newTestApp().Hosts
	state := store.State{
		Hosts:    hosts,
		Settings: domain.DefaultSettings(),
		OpenTabs: []domain.Session{
			{ID: "a", HostID: "local", Title: "Local", Status: domain.SessionConnected},
			{ID: "b", HostID: "local", Title: "Local", RootID: "a", Status: domain.SessionConnected},
		},
		Layouts: map[string]*domain.Pane{"a": {
			Direction: domain.SplitHorizontal,
			Children:  []*domain.Pane{{SessionID: "a"}, {SessionID: "b"}},
		}},
	}
	if err := s.Save(state); err != nil {
		t.Fatal(err)
	}
	app := New()
	if err := app.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	defer app.CloseAll()
	if len(app.Sessions) != 2 || app.splitTrees["a"] == nil {
		t.Fatalf("sessions=%d layouts=%+v", len(app.Sessions), app.splitTrees)
	}
	if got := domain.PaneSessions(app.splitTrees["a"]); len(got) != 2 {
		t.Fatalf("panes = %v", got)
	}
	for _, session := range app.Sessions {
		if session.Status != domain.SessionConnected || !session.Local {
			t.Fatalf("restored local pane = %+v", session)
		}
	}
}

func TestRestoredSessionIDsAreNotReused(t *testing.T) {
	app := New()
	app.Sessions = []domain.Session{{ID: "session-1"}, {ID: "session-2"}}
	if id := app.newSessionID(); id != "session-3" {
		t.Fatalf("new ID = %q", id)
	}
}

func TestBrokenLayoutRestoresAsSeparateTabs(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(store.State{
		Settings: domain.DefaultSettings(),
		OpenTabs: []domain.Session{{ID: "a"}, {ID: "b", RootID: "a"}},
		Layouts:  map[string]*domain.Pane{"a": {Direction: domain.SplitVertical, Children: []*domain.Pane{nil, {SessionID: "b"}}}},
	}); err != nil {
		t.Fatal(err)
	}
	app := New()
	if err := app.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	defer app.CloseAll()
	if len(app.Sessions) != 2 || len(app.splitTrees) != 0 || app.Sessions[1].RootID != "" {
		t.Fatalf("sessions=%+v layouts=%+v", app.Sessions, app.splitTrees)
	}
}

func TestRestoreLocalTabAfterHostImport(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(store.State{
		Settings: domain.DefaultSettings(),
		OpenTabs: []domain.Session{
			{ID: "local-tab", HostID: "local", Local: true, CustomTitle: "Build console"},
			{ID: "removed-host", HostID: "missing"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	app := New()
	if err := app.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	defer app.CloseAll()
	if app.terminals["local-tab"] == nil || app.Sessions[0].Status != domain.SessionConnected {
		t.Fatal("local tab was not restored after importing a vault without a local host")
	}
	if got := app.Sessions[0].TabTitle(); got != "Build console" {
		t.Fatalf("restored tab title = %q", got)
	}
	if app.Sessions[1].Status != domain.SessionClosed || app.Sessions[1].Error == "" {
		t.Fatal("missing saved host was left connecting forever")
	}
}
