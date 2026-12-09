package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNormalizeFontSettings(t *testing.T) {
	for _, test := range []struct {
		settings      Settings
		interfaceFont InterfaceFont
		terminalFont  TerminalFont
	}{
		{Settings{}, InterfaceFontSystem, TerminalFontSystem},
		{Settings{InterfaceFont: InterfaceFontInter, TerminalFont: TerminalFontJetBrainsMonoNL}, InterfaceFontInter, TerminalFontJetBrainsMonoNL},
		{Settings{InterfaceFont: InterfaceFontJetBrainsMonoNL, TerminalFont: TerminalFontInter}, InterfaceFontJetBrainsMonoNL, TerminalFontInter},
		{Settings{InterfaceFont: InterfaceFontSarasaFixedSC, TerminalFont: TerminalFontNotoSansSC}, InterfaceFontSarasaFixedSC, TerminalFontNotoSansSC},
		{Settings{InterfaceFont: InterfaceFontNotoSansSC, TerminalFont: TerminalFontSarasaFixedSC}, InterfaceFontNotoSansSC, TerminalFontSarasaFixedSC},
		{Settings{InterfaceFont: InterfaceFontGeistSans, TerminalFont: TerminalFontGeistMono}, InterfaceFontGeistSans, TerminalFontGeistMono},
		{Settings{InterfaceFont: InterfaceFontGeistMono, TerminalFont: TerminalFontGeistSans}, InterfaceFontGeistMono, TerminalFontGeistSans},
		{Settings{InterfaceFont: "unknown", TerminalFont: "unknown"}, InterfaceFontSystem, TerminalFontSystem},
	} {
		got := NormalizeSettings(test.settings)
		if got.InterfaceFont != test.interfaceFont || got.TerminalFont != test.terminalFont {
			t.Fatalf("wanted (%q, %q), got (%q, %q)", test.interfaceFont, test.terminalFont, got.InterfaceFont, got.TerminalFont)
		}
	}
}

func TestSSHReconnectSettingsLimits(t *testing.T) {
	legacy := NormalizeSettings(Settings{})
	if legacy.SSHReconnectAttempts != 5 || legacy.SSHReconnectSeconds != 60 || legacy.SSHAutoReconnect {
		t.Fatalf("legacy defaults changed the stored switch or omitted limits: %+v", legacy)
	}
	limits := NormalizeSettings(Settings{SSHReconnectAttempts: 99, SSHReconnectSeconds: 999})
	if limits.SSHReconnectAttempts != 20 || limits.SSHReconnectSeconds != 300 {
		t.Fatalf("invalid limits: %+v", limits)
	}
	host := NormalizeHost(Host{Protocol: ProtocolTelnet, SSHUseTmux: true})
	if host.SSHUseTmux {
		t.Fatal("tmux option must only apply to SSH")
	}
}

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
	if settings.UIStyle != UIStyleAuto {
		t.Fatal("new installations must choose a UI style automatically")
	}
	if settings.ColorScheme != ColorSchemeDefault {
		t.Fatal("new installations must use the default palette")
	}
	if settings.SidebarHidden {
		t.Fatal("new installations must show navigation")
	}
	if settings.FilePreviewDisabled {
		t.Fatal("new installations must enable file previews")
	}
	if settings.TerminalEnhancementsDisabled {
		t.Fatal("new installations must enable enhanced terminal rendering")
	}
}

func TestColorSchemeNormalization(t *testing.T) {
	for _, scheme := range []ColorScheme{
		ColorSchemeDefault, ColorSchemeGraphite, ColorSchemeForest, ColorSchemeViolet, ColorSchemeAmber,
		ColorSchemeOcean, ColorSchemeTeal, ColorSchemeRose, ColorSchemeTerracotta, ColorSchemeOlive,
		"", "unknown",
	} {
		want := scheme
		if want == "" || want == "unknown" {
			want = ColorSchemeDefault
		}
		got := NormalizeSettings(Settings{ColorScheme: scheme, ThemeMode: ThemeDark, UIStyle: UIStyleGlass})
		if got.ColorScheme != want || got.ThemeMode != ThemeDark || got.UIStyle != UIStyleGlass {
			t.Errorf("normalizing %q changed appearance preferences: %+v", scheme, got)
		}
	}
}

func TestCustomColorNormalization(t *testing.T) {
	for _, tc := range []struct {
		input, want string
	}{
		{" #12AB34 ", "#12ab34"},
		{"00FF0080", "#00ff0080"},
		{"#00FF00FF", "#00ff00"},
		{"#badhex", ""},
	} {
		got := NormalizeSettings(Settings{ColorScheme: ColorSchemeCustom, CustomAccent: tc.input})
		scheme := ColorSchemeCustom
		if tc.want == "" {
			scheme = ColorSchemeDefault
		}
		if got.CustomAccent != tc.want || got.ColorScheme != scheme {
			t.Errorf("%q normalized to %q, %q, want %q, %q", tc.input, got.ColorScheme, got.CustomAccent, scheme, tc.want)
		}
	}
}

func TestFileManagerModeDefaultsAndOverrides(t *testing.T) {
	for _, tc := range []struct {
		mode, desktop, mobile FileManagerMode
	}{
		{"", FileManagerTerminal, FileManagerGraphical},
		{"unknown", FileManagerTerminal, FileManagerGraphical},
		{FileManagerGraphical, FileManagerGraphical, FileManagerGraphical},
		{FileManagerTerminal, FileManagerTerminal, FileManagerTerminal},
	} {
		settings := NormalizeSettings(Settings{FileManagerMode: tc.mode})
		if settings.ResolvedFileManagerMode(false) != tc.desktop || settings.ResolvedFileManagerMode(true) != tc.mobile {
			t.Fatalf("unexpected desktop or mobile mode for %q", tc.mode)
		}
	}
}

func TestFilePreviewSettingsCompatibility(t *testing.T) {
	for _, tc := range []struct {
		input    string
		disabled bool
	}{
		{`{"themeMode":"dark","terminalFontSize":17}`, false},
		{`{"themeMode":"dark","terminalFontSize":17,"filePreviewDisabled":true}`, true},
		{`{"themeMode":"dark","terminalFontSize":17,"filePreviewDisabled":false}`, false},
	} {
		var settings Settings
		if err := json.Unmarshal([]byte(tc.input), &settings); err != nil {
			t.Fatal(err)
		}
		settings = NormalizeSettings(settings)
		if settings.FilePreviewDisabled != tc.disabled || settings.ThemeMode != ThemeDark || settings.TerminalFontSize != 17 {
			t.Fatal("normalizing the preview preference changed saved settings")
		}
	}
}

func TestSidebarVisibilitySettingsCompatibility(t *testing.T) {
	for _, tc := range []struct {
		input  string
		hidden bool
	}{
		{`{"themeMode":"dark","terminalFontSize":17}`, false},
		{`{"themeMode":"dark","terminalFontSize":17,"sidebarHidden":true}`, true},
		{`{"themeMode":"dark","terminalFontSize":17,"sidebarHidden":false}`, false},
	} {
		var settings Settings
		if err := json.Unmarshal([]byte(tc.input), &settings); err != nil {
			t.Fatal(err)
		}
		settings = NormalizeSettings(settings)
		if settings.SidebarHidden != tc.hidden || settings.ThemeMode != ThemeDark || settings.TerminalFontSize != 17 {
			t.Fatal("normalizing navigation visibility changed saved preferences")
		}
	}
}

func TestUIStyleLegacySettingsAndPlatformDefaults(t *testing.T) {
	for _, input := range []string{
		`{"themeMode":"dark","terminalFontSize":17}`,
		`{"uiStyle":"unknown","themeMode":"dark","terminalFontSize":17}`,
	} {
		var settings Settings
		if err := json.Unmarshal([]byte(input), &settings); err != nil {
			t.Fatal(err)
		}
		settings = NormalizeSettings(settings)
		if settings.UIStyle != UIStyleAuto || settings.ThemeMode != ThemeDark || settings.TerminalFontSize != 17 {
			t.Fatalf("legacy settings changed unrelated preferences: %+v", settings)
		}
		for _, platform := range []string{"darwin", "linux", "windows"} {
			for _, supported := range []bool{false, true} {
				glass := ResolveUIStyle(settings.UIStyle, platform, supported) == UIStyleGlass
				if glass != (platform == "darwin" && supported) {
					t.Fatalf("auto mode on %s (native=%v) resolved glass=%v", platform, supported, glass)
				}
				for _, override := range []UIStyle{UIStyleClassic, UIStyleGlass} {
					if ResolveUIStyle(override, platform, supported) != override {
						t.Fatal("platform default overrode an explicit user choice")
					}
				}
			}
		}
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
