package store

import (
	"fmt"
	"os"
	"testing"

	"netcatty/internal/domain"
)

func TestFilePreviewRoundTripAndLegacyDefault(t *testing.T) {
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
			if err != nil || !found || state.Settings.FilePreviewDisabled {
				t.Fatalf("legacy preview default: found=%v disabled=%v err=%v", found, state.Settings.FilePreviewDisabled, err)
			}
			for _, disabled := range []bool{true, false} {
				state.Settings.FilePreviewDisabled = disabled
				if err := s.Save(state); err != nil {
					t.Fatal(err)
				}
				reopened, err := Open(dir)
				if err != nil {
					t.Fatal(err)
				}
				loaded, found, err := reopened.Load()
				if err != nil || !found || loaded.Settings.FilePreviewDisabled != disabled {
					t.Fatalf("preview round trip: found=%v disabled=%v err=%v", found, loaded.Settings.FilePreviewDisabled, err)
				}
				if loaded.Settings.ThemeMode != domain.ThemeDark || loaded.Settings.TerminalFontSize != 17 ||
					len(loaded.Hosts) != 1 || loaded.Hosts[0].Label != "My server" {
					t.Fatal("saving the preview preference changed existing vault data")
				}
			}
		})
	}
}

func TestFileManagerModeRoundTrip(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []domain.FileManagerMode{"", domain.FileManagerGraphical, domain.FileManagerTerminal} {
		state := State{Settings: domain.DefaultSettings()}
		state.Settings.FileManagerMode = mode
		if err := s.Save(state); err != nil {
			t.Fatal(err)
		}
		reloaded, found, err := s.Load()
		if err != nil || !found || reloaded.Settings.FileManagerMode != mode {
			t.Fatalf("file manager mode %q: reloaded %q, found=%v, err=%v", mode, reloaded.Settings.FileManagerMode, found, err)
		}
	}
}
