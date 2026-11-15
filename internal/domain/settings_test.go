package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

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

func TestLanguageNormalization(t *testing.T) {
	for input, want := range map[string]string{
		"": LanguageSystem, "system": LanguageSystem, "unknown": LanguageSystem,
		"en": LanguageEnglish, "en-US": LanguageEnglish, "EN_gb": LanguageEnglish,
		"zh": LanguageChinese, "zh-CN": LanguageChinese, " zh_Hans ": LanguageChinese,
		"zh-SG": LanguageChinese, "zh-Hans-CN": LanguageChinese,
		"zh-TW": LanguageSystem, "zh-Hant": LanguageSystem,
	} {
		got := NormalizeSettings(Settings{Language: input})
		if got.Language != want {
			t.Errorf("language %q normalized to %q, want %q", input, got.Language, want)
		}
	}
	var legacy Settings
	if err := json.Unmarshal([]byte(`{"themeMode":"dark","terminalFontSize":16}`), &legacy); err != nil {
		t.Fatal(err)
	}
	legacy = NormalizeSettings(legacy)
	if legacy.Language != LanguageSystem || legacy.ThemeMode != ThemeDark || legacy.TerminalFontSize != 16 {
		t.Fatal("old settings lost values when adding language")
	}
}

func TestSettingsIgnoreLegacyTitleBarMode(t *testing.T) {
	for _, mode := range []string{"", "auto", "system", "integrated", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			var settings Settings
			if err := json.Unmarshal([]byte(`{"titleBarMode":"`+mode+`","themeMode":"light","terminalFontSize":17,"verifyHostKeys":true}`), &settings); err != nil {
				t.Fatal(err)
			}
			settings = NormalizeSettings(settings)
			if settings.ThemeMode != ThemeLight || settings.TerminalFontSize != 17 || !settings.VerifyHostKeys {
				t.Fatalf("legacy title bar field affected other settings: %+v", settings)
			}
			data, err := json.Marshal(settings)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), "titleBarMode") {
				t.Fatal("retired title bar preference is still serialized")
			}
		})
	}
}
