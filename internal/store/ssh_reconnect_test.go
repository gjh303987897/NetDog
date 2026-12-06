package store

import (
	"os"
	"testing"

	"netdog/internal/domain"
)

func TestSSHReconnectSettingsAndSessionRoundTrip(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	legacy := []byte(`{"version":4,"settings":{"sshAutoReconnect":false},"hosts":[{"id":"edge","hostname":"example.net"}]}`)
	if err := os.WriteFile(s.path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	state, found, err := s.Load()
	if err != nil || !found || state.Settings.SSHAutoReconnect || state.Settings.SSHUseTmux ||
		state.Settings.SSHReconnectAttempts != 5 || state.Settings.SSHReconnectSeconds != 60 ||
		state.Hosts[0].SSHUseTmux {
		t.Fatalf("old state did not load with compatible SSH settings: %+v %v", state, err)
	}
	state.Settings.SSHAutoReconnect = true
	state.Settings.SSHUseTmux = true
	state.Settings.SSHReconnectAttempts, state.Settings.SSHReconnectSeconds = 3, 16
	state.Hosts[0].SSHUseTmux = true
	const name = "netdog-a1b2c3d4"
	state.OpenTabs = []domain.Session{
		{ID: "tab", HostID: "edge", SSHSessionName: name, Encoding: domain.TerminalGB18030},
		{ID: "older-tab", HostID: "edge"},
	}
	if err := s.Save(state); err != nil {
		t.Fatal(err)
	}
	got, found, err := s.Load()
	if err != nil || !found || !got.Settings.SSHAutoReconnect || !got.Settings.SSHUseTmux ||
		got.Settings.SSHReconnectAttempts != 3 || got.Settings.SSHReconnectSeconds != 16 ||
		!got.Hosts[0].SSHUseTmux || len(got.OpenTabs) != 2 || got.OpenTabs[0].SSHSessionName != name ||
		got.OpenTabs[0].Encoding != domain.TerminalGB18030 || got.OpenTabs[1].Encoding != domain.TerminalUTF8 {
		t.Fatalf("SSH settings were not persisted: %+v %v", got, err)
	}
}
