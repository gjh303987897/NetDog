package store

import (
	"os"
	"testing"

	"netcatty/internal/domain"
)

func TestLanguageRoundTripAndLegacyDefault(t *testing.T) {
	for _, language := range []string{domain.LanguageSystem, domain.LanguageEnglish, domain.LanguageChinese} {
		t.Run(language, func(t *testing.T) {
			s, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			settings := domain.DefaultSettings()
			settings.Language = language
			if err := s.Save(State{
				Settings: settings,
				Hosts:    []domain.Host{{ID: "user", Label: "Settings", Hostname: "example.net"}},
			}); err != nil {
				t.Fatal(err)
			}
			state, found, err := s.Load()
			if err != nil || !found || state.Settings.Language != language {
				t.Fatalf("language round trip: found=%v err=%v settings=%+v", found, err, state.Settings)
			}
			if len(state.Hosts) != 1 || state.Hosts[0].Label != "Settings" {
				t.Fatal("language preference changed user data")
			}
		})
	}
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Path(), []byte(`{"version":4,"settings":{"themeMode":"dark","terminalFontSize":17}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	state, found, err := s.Load()
	if err != nil || !found || state.Settings.Language != domain.LanguageSystem ||
		state.Settings.ThemeMode != domain.ThemeDark || state.Settings.TerminalFontSize != 17 {
		t.Fatalf("legacy settings: found=%v err=%v settings=%+v", found, err, state.Settings)
	}
}
