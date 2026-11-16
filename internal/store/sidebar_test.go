package store

import (
	"fmt"
	"os"
	"testing"

	"netcatty/internal/domain"
)

func TestSidebarVisibilityRoundTripAndLegacyDefault(t *testing.T) {
	for _, version := range []int{3, 4} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			dir := t.TempDir()
			s, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			legacy := fmt.Sprintf(`{"version":%d,"settings":{"themeMode":"dark","terminalFontSize":17},"hosts":[{"id":"user","label":"My server","hostname":"example.net"}]}`, version)
			if err := os.WriteFile(s.Path(), []byte(legacy), 0o600); err != nil {
				t.Fatal(err)
			}
			state, found, err := s.Load()
			if err != nil || !found || state.Settings.SidebarHidden {
				t.Fatalf("legacy navigation: found=%v hidden=%v err=%v", found, state.Settings.SidebarHidden, err)
			}
			for _, hidden := range []bool{true, false} {
				state.Settings.SidebarHidden = hidden
				if err := s.Save(state); err != nil {
					t.Fatal(err)
				}
				reopened, err := Open(dir)
				if err != nil {
					t.Fatal(err)
				}
				loaded, found, err := reopened.Load()
				if err != nil || !found || loaded.Settings.SidebarHidden != hidden {
					t.Fatalf("visibility round trip: found=%v hidden=%v err=%v", found, loaded.Settings.SidebarHidden, err)
				}
				if loaded.Settings.ThemeMode != domain.ThemeDark || loaded.Settings.TerminalFontSize != 17 ||
					len(loaded.Hosts) != 1 || loaded.Hosts[0].Label != "My server" {
					t.Fatal("saving navigation visibility changed existing vault data")
				}
			}
		})
	}
}
