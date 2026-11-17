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
