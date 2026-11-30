package store

import (
	"os"
	"testing"
)

func TestTerminalHighlightsPreserveVaultSettings(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	legacy := `{"version":3,"settings":{"terminalFontSize":17},"hosts":[{"id":"host","label":"Server","hostname":"example.net"}]}`
	if err := os.WriteFile(s.Path(), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	state, found, err := s.Load()
	if err != nil || !found || len(state.Hosts) != 1 {
		t.Fatalf("legacy vault: found=%v hosts=%d error=%v", found, len(state.Hosts), err)
	}
	if state.Settings.TerminalOutputDisabled || state.Settings.TerminalEnhancementsDisabled || state.Settings.TerminalLogDisabled || state.Settings.TerminalStatusDisabled {
		t.Fatal("enhanced terminal rendering should default to enabled for legacy vaults")
	}
	if !state.Settings.TerminalCommandOutputEnabled("ffmpeg") {
		t.Fatal("legacy vault should enable every command by default")
	}
	state.Settings.TerminalOutputDisabled = true
	state.Settings.SetTerminalCommandOutputEnabled("ffmpeg", false)
	state.Settings.SetTerminalCommandOutputEnabled("docker compose ps", false)
	state.Settings.TerminalEnhancementsDisabled = true
	state.Settings.TerminalLogDisabled = true
	state.Settings.TerminalStatusDisabled = true
	state.Hosts[0].TerminalLogRules = "retry\n/HTTP [45][0-9]{2}/"
	if err := s.Save(state); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	loaded, found, err := s.Load()
	if err != nil || !found || len(loaded.Hosts) != 1 {
		t.Fatalf("reopen vault: found=%v hosts=%d error=%v", found, len(loaded.Hosts), err)
	}
	if !loaded.Settings.TerminalOutputDisabled || !loaded.Settings.TerminalEnhancementsDisabled || !loaded.Settings.TerminalLogDisabled || !loaded.Settings.TerminalStatusDisabled ||
		loaded.Settings.TerminalFontSize != 17 || loaded.Hosts[0].TerminalLogRules != state.Hosts[0].TerminalLogRules {
		t.Fatal("terminal preferences were lost or affected existing vault settings")
	}
	if loaded.Settings.TerminalCommandOutputEnabled("ffmpeg") || loaded.Settings.TerminalCommandOutputEnabled("docker compose ps") ||
		!loaded.Settings.TerminalCommandOutputEnabled("docker ps") {
		t.Fatal("vault round trip lost individual command preferences")
	}
}
