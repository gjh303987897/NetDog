package domain

import "testing"

func TestNormalizeSettings(t *testing.T) {
	settings := NormalizeSettings(Settings{ThemeMode: "invalid", ScrollbackLines: -1, TerminalFontSize: 99})
	if settings.ThemeMode != ThemeSystem {
		t.Fatalf("theme = %q", settings.ThemeMode)
	}
	if settings.ScrollbackLines != 3000 || settings.TerminalFontSize != 13 {
		t.Fatalf("settings = %+v", settings)
	}
}

func TestDefaultSettings(t *testing.T) {
	settings := DefaultSettings()
	if !settings.VerifyHostKeys || !settings.ConfirmMultiline || !settings.SSHAutoReconnect {
		t.Fatalf("settings = %+v", settings)
	}
}
