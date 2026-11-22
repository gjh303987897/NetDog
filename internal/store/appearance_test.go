package store

import (
	"os"
	"testing"

	"netcatty/internal/domain"
)

func TestUIStyleRoundTripAndLegacyDefault(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	legacy := `{"version":4,"settings":{"themeMode":"dark","terminalFontSize":17},"hosts":[{"id":"user","label":"My server","hostname":"example.net"}]}`
	if err := os.WriteFile(s.Path(), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	state, found, err := s.Load()
	if err != nil || !found || state.Settings.UIStyle != domain.UIStyleAuto || state.Settings.ColorScheme != domain.ColorSchemeDefault {
		t.Fatalf("legacy appearance defaults: found=%v err=%v settings=%+v", found, err, state.Settings)
	}
	state.Settings.ColorScheme = domain.ColorSchemeViolet
	for _, style := range []domain.UIStyle{domain.UIStyleGlass, domain.UIStyleClassic, domain.UIStyleAuto} {
		state.Settings.UIStyle = style
		if err := s.Save(state); err != nil {
			t.Fatal(err)
		}
		// Reopen the actual vault to verify the durable setting, not memory.
		reopened, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		loaded, found, err := reopened.Load()
		if err != nil || !found || loaded.Settings.UIStyle != style || loaded.Settings.ColorScheme != domain.ColorSchemeViolet {
			t.Fatalf("appearance round trip: found=%v err=%v settings=%+v", found, err, loaded.Settings)
		}
		if loaded.Settings.ThemeMode != domain.ThemeDark || loaded.Settings.TerminalFontSize != 17 ||
			len(loaded.Hosts) != 1 || loaded.Hosts[0].Label != "My server" {
			t.Fatal("saving the appearance changed existing vault data")
		}
	}
}
