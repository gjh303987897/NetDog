package domain

import "testing"

func TestTerminalCommandOutputPreferencesAreIndependent(t *testing.T) {
	settings := DefaultSettings()
	if !settings.TerminalCommandOutputEnabled("ls") {
		t.Fatal("formatting should default to enabled")
	}
	settings.SetTerminalCommandOutputEnabled("ls", false)
	before := settings
	settings.TerminalOutputDisabled = true
	settings.SetTerminalCommandOutputEnabled("df", false)
	settings.SetTerminalCommandOutputEnabled("ls", true)
	if !settings.TerminalCommandOutputEnabled("ls") || settings.TerminalCommandOutputEnabled("df") ||
		!settings.TerminalCommandOutputEnabled("ffmpeg") {
		t.Fatal("individual preferences should remain independent while the master switch is off")
	}
	if before.TerminalCommandOutputEnabled("ls") || !before.TerminalCommandOutputEnabled("df") {
		t.Fatal("changing a preference modified a previous settings value")
	}
	settings.SetTerminalCommandOutputEnabled("df", true)
	if settings.TerminalCommandOutputDisabled != nil {
		t.Fatal("default preferences should be omitted")
	}
}
