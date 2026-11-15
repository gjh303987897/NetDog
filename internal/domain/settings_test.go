package domain

import "testing"

func TestNormalizeSettings(t *testing.T) {
	settings := NormalizeSettings(Settings{ThemeMode: "invalid", TitleBarMode: "invalid", ScrollbackLines: -1, TerminalFontSize: 99})
	if settings.ThemeMode != ThemeSystem {
		t.Fatalf("theme = %q", settings.ThemeMode)
	}
	if settings.ScrollbackLines != 3000 || settings.TerminalFontSize != 13 {
		t.Fatalf("settings = %+v", settings)
	}
	if settings.TitleBarMode != TitleBarAuto {
		t.Fatalf("title bar = %q", settings.TitleBarMode)
	}
}

func TestDefaultSettings(t *testing.T) {
	settings := DefaultSettings()
	if !settings.VerifyHostKeys || !settings.ConfirmMultiline || !settings.SSHAutoReconnect {
		t.Fatalf("settings = %+v", settings)
	}
	if settings.TitleBarMode != TitleBarAuto {
		t.Fatalf("title bar = %q", settings.TitleBarMode)
	}
}

func TestTitleBarModes(t *testing.T) {
	for _, platform := range []string{"linux", "darwin", "windows", "unknown"} {
		for _, mode := range []TitleBarMode{"", "invalid", TitleBarAuto, TitleBarSystem, TitleBarIntegrated} {
			t.Run(platform+"/"+string(mode), func(t *testing.T) {
				want := mode
				if mode != TitleBarSystem && mode != TitleBarIntegrated {
					want = TitleBarSystem
					if platform == "darwin" || platform == "windows" {
						want = TitleBarIntegrated
					}
				}
				if got := ResolveTitleBar(mode, platform); got != want {
					t.Fatalf("resolved = %q, want %q", got, want)
				}
				normalized := NormalizeSettings(Settings{TitleBarMode: mode})
				if got := ResolveTitleBar(normalized.TitleBarMode, platform); got != want {
					t.Fatalf("normalized result = %q, want %q", got, want)
				}
			})
		}
	}
}
