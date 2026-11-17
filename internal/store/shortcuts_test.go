package store

import (
	"os"
	"reflect"
	"testing"

	"netcatty/internal/domain"
)

func TestShortcutSettingsRoundTripAndLegacyCompatibility(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	legacy := `{"version":4,"settings":{"themeMode":"dark","terminalFontSize":17},"hosts":[{"id":"mine","label":"My server","hostname":"example.net"}]}`
	if err := os.WriteFile(s.Path(), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	state, found, err := s.Load()
	if err != nil || !found || len(state.Settings.Shortcuts) != 0 {
		t.Fatalf("legacy shortcuts: found=%v err=%v", found, err)
	}
	state.Settings.Shortcuts = map[domain.ShortcutAction]domain.Shortcut{
		domain.ShortcutMonitor:     {Key: "P", Ctrl: true, Alt: true},
		domain.ShortcutFileManager: {},
		domain.ShortcutClosePane:   {Key: "F7"},
	}
	state.OpenTabs = []domain.Session{{ID: "a", Local: true}, {ID: "b", RootID: "a", Local: true}}
	root := &domain.Pane{SessionID: "a"}
	domain.SplitPaneToward(&root, "a", "b", domain.PaneUp)
	state.Layouts = map[string]*domain.Pane{"a": root}
	if err := s.Save(state); err != nil {
		t.Fatal(err)
	}
	loaded, found, err := s.Load()
	if err != nil || !found {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(state.Settings.Shortcuts, loaded.Settings.Shortcuts) ||
		loaded.Settings.ThemeMode != domain.ThemeDark || loaded.Settings.TerminalFontSize != 17 ||
		len(loaded.Hosts) != 1 || loaded.Hosts[0].Label != "My server" ||
		!reflect.DeepEqual(domain.PaneSessions(loaded.Layouts["a"]), []string{"b", "a"}) {
		t.Fatal("shortcut or directional-layout round trip changed existing vault data")
	}
}

func TestSwappedLayoutAndShortcutRoundTrip(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := &domain.Pane{Direction: domain.SplitVertical, Percent: 65, Children: []*domain.Pane{
		{SessionID: "a"},
		{Direction: domain.SplitHorizontal, Percent: 30, Children: []*domain.Pane{{SessionID: "b"}, {SessionID: "c"}}},
	}}
	state := State{
		Settings: domain.DefaultSettings(),
		OpenTabs: []domain.Session{{ID: "a", Local: true}, {ID: "b", RootID: "a", Local: true}, {ID: "c", RootID: "a", Local: true}},
		Layouts:  map[string]*domain.Pane{"a": root},
	}
	state.Settings.Shortcuts = map[domain.ShortcutAction]domain.Shortcut{
		domain.ShortcutSwapLeft: {Key: "F9"}, domain.ShortcutSwapDown: {},
	}
	if !domain.SwapPanes(root, "a", "c") {
		t.Fatal("could not swap root and nested child")
	}
	if err := s.Save(state); err != nil {
		t.Fatal(err)
	}
	loaded, found, err := s.Load()
	if err != nil || !found {
		t.Fatalf("load swapped layout: found=%v err=%v", found, err)
	}
	if !reflect.DeepEqual(loaded.Layouts["a"], root) ||
		!reflect.DeepEqual(loaded.Settings.Shortcuts, state.Settings.Shortcuts) ||
		!reflect.DeepEqual(loaded.OpenTabs, state.OpenTabs) {
		t.Fatal("swap changed sessions, proportions or shortcut overrides on disk")
	}
}

func TestShortcutConflictsRemainInspectableAfterLoad(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	state := State{Settings: domain.DefaultSettings()}
	state.Settings.Shortcuts = map[domain.ShortcutAction]domain.Shortcut{
		domain.ShortcutMonitor:     {Key: "F8"},
		domain.ShortcutFileManager: {Key: "F8"},
		domain.ShortcutSidebar:     {},
	}
	if err := s.Save(state); err != nil {
		t.Fatal(err)
	}
	loaded, found, err := s.Load()
	if err != nil || !found {
		t.Fatalf("load: found=%v err=%v", found, err)
	}
	if !reflect.DeepEqual(loaded.Settings.Shortcuts, state.Settings.Shortcuts) {
		t.Fatal("loading silently removed a conflicting or disabled binding")
	}
	conflicts := domain.ConflictingShortcuts(loaded.Settings.Shortcuts, "linux",
		domain.ShortcutMonitor, domain.Shortcut{Key: "F8"})
	if len(conflicts) != 1 || conflicts[0].Action != domain.ShortcutFileManager {
		t.Fatalf("loaded conflict cannot be identified: %+v", conflicts)
	}
	effective := domain.EffectiveShortcuts(loaded.Settings.Shortcuts, "linux")
	if effective[domain.ShortcutMonitor].Key != "F8" || effective[domain.ShortcutFileManager].Key != "" {
		t.Fatal("conflicting keys can dispatch more than one action")
	}
}
