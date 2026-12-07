package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/store"
)

func TestFontSettingsSelectIndependently(t *testing.T) {
	for _, platform := range []string{"linux", "android", "ios"} {
		t.Run(platform, func(t *testing.T) {
			a := New()
			t.Cleanup(a.CloseAll)
			vault, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := a.AttachStore(vault); err != nil {
				t.Fatal(err)
			}
			a.Settings.Language = domain.LanguageEnglish
			width := 1040
			if platform == "linux" {
				a.WindowOptions(platform)
				a.Section = SectionSettings
				a.Sessions = []domain.Session{{ID: "live", Title: "Live shell", Local: true, Status: domain.SessionConnected}}
				a.Active = "live"
				extensionTerminal(t, a, "live")
			} else {
				a.MobileWindowOptions(platform)
				a.mobile.page = mobileSettings
				width = 390
			}
			shell := a.terminals["live"]
			tt := ui.NewTesterWith(a.View, width, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			choose := func(label, option string) {
				t.Helper()
				click(label)
				click(option)
				tt.Frame()
			}

			choose("Choose interface font", "Inter")
			if !strings.Contains(a.theme.Font, "Inter") || a.Settings.TerminalFont != domain.TerminalFontSystem {
				t.Fatalf("interface font selection affected the terminal or did not load Inter: %q", a.theme.Font)
			}
			click("Bundled font licenses")
			if !tt.HasText("The Inter Project Authors") || !tt.HasText("The JetBrains Mono Project Authors") {
				t.Fatal("the bundled licenses are missing their copyright notices")
			}
			click("Close")

			tt.Scroll(float32(width-45), 550, 0, 10000)
			choose("Choose terminal font", "JetBrains Mono NL")
			if a.Settings.TerminalFont != domain.TerminalFontJetBrainsMonoNL ||
				!strings.Contains(a.mobileTerminalFont(24).Family, "JetBrains Mono NL") ||
				!strings.Contains(a.theme.Font, "Inter") || a.terminals["live"] != shell {
				t.Fatal("terminal font switch did not load JetBrains Mono NL independently or replaced the live terminal")
			}
			saved, found, err := vault.Load()
			if err != nil || !found || saved.Settings.InterfaceFont != domain.InterfaceFontInter ||
				saved.Settings.TerminalFont != domain.TerminalFontJetBrainsMonoNL {
				t.Fatalf("font choices were not saved: found=%v err=%v", found, err)
			}
			choose("Choose terminal font", "System default")
			if a.Settings.TerminalFont != domain.TerminalFontSystem || a.mobileTerminalFont(24).Family != "monospace" {
				t.Fatal("could not restore the default terminal font")
			}
			tt.Scroll(float32(width-45), 550, 0, -10000)
			choose("Choose interface font", "System default")
			if a.Settings.InterfaceFont != domain.InterfaceFontSystem || a.theme.Font != "" {
				t.Fatal("could not restore the default interface font")
			}
		})
	}
}
