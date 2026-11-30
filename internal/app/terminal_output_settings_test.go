package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/terminaloutput"
)

func TestCommandOutputSettingsOnDesktopAndMobile(t *testing.T) {
	for _, platform := range []string{"linux", "android", "ios"} {
		t.Run(platform, func(t *testing.T) {
			a := newTestApp()
			t.Cleanup(a.CloseAll)
			a.Settings.Language = domain.LanguageEnglish
			width, height := float32(920), float32(800)
			if platform == "linux" {
				a.WindowOptions(platform)
				a.Section = SectionSettings
			} else {
				a.MobileWindowOptions(platform)
				a.showMobilePage(mobileSettings)
				width, height = 390, 780
			}
			tt := ui.NewTester(a.View, int(width), int(height))
			showTerminalSettings := func() {
				t.Helper()
				if rect, ok := tt.Find("Show formatted command output"); !ok || rect.Y+rect.H > height-80 {
					tt.Scroll(width-100, height-120, 0, 1800)
				}
			}
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatalf("%s: %v", label, err)
				}
				tt.Frame()
			}
			showTerminalSettings()
			click("Show formatted command output")
			click("Format output by command")
			if !a.settingsOutput || !tt.HasText("Formatted output is off.") {
				t.Fatal("the command page did not show the master switch state")
			}
			click("Format output for docker compose ps")
			if a.Settings.TerminalCommandOutputEnabled("docker compose ps") || !a.Settings.TerminalCommandOutputEnabled("docker ps") {
				t.Fatal("changing Compose output affected the wrong command")
			}
			tt.Scroll(width-100, height-120, 0, 1800)
			click("Format output for wc")
			click("Back to settings")
			showTerminalSettings()
			click("Show formatted command output")
			if a.settingsOutput || a.Settings.TerminalOutputDisabled || a.Settings.TerminalCommandOutputEnabled("docker compose ps") ||
				a.Settings.TerminalCommandOutputEnabled("wc") {
				t.Fatal("returning to settings or enabling the master switch lost command preferences")
			}
		})
	}
}

func TestDisabledCommandOutputCannotBeRestoredWithShortcut(t *testing.T) {
	a := terminalOutputApp(t)
	ext := a.extension("one")
	a.Settings.SetTerminalCommandOutputEnabled("ls", false)
	lens := terminaloutput.InspectLens("dev$ ls -a\n.hidden\ndev$ ")
	if lens == nil {
		t.Fatal("test did not produce a directory result")
	}
	ext.lens = &terminalLensView{Lens: lens, open: true}
	a.toggleTerminalOutput("one")
	if a.formattedTerminalOutput("one") != nil || ext.rawOutput {
		t.Fatal("the shortcut overrode an individual preference")
	}
	ext.FFmpeg = ffmpegTestProgress()
	if a.formattedTerminalOutput("one") == nil {
		t.Fatal("an enabled formatter was affected by a different command")
	}
	a.Settings.SetTerminalCommandOutputEnabled("ffmpeg", false)
	a.toggleTerminalOutput("one")
	if a.formattedTerminalOutput("one") != nil || ext.rawOutput {
		t.Fatal("the shortcut overrode the FFmpeg preference")
	}
	a.Settings.SetTerminalCommandOutputEnabled("ls", true)
	if a.formattedTerminalOutput("one") == nil {
		t.Fatal("the original result was lost when the command was re-enabled")
	}
}
