package domain

import "testing"

func TestTerminalEncodingDefaultsForOldOrUnsupportedTabs(t *testing.T) {
	for _, value := range []TerminalEncoding{"", "UTF-8", "unknown"} {
		session := NormalizeSession(Session{Encoding: value})
		if session.Encoding != TerminalUTF8 || session.Encoding.Label() != "UTF-8" {
			t.Fatalf("encoding %q normalized to %+v", value, session)
		}
	}
}

func TestSessionDefaultsAndStatus(t *testing.T) {
	session := NormalizeSession(Session{})
	if session.Title != "Terminal" || session.Status != SessionConnecting {
		t.Fatalf("session = %+v", session)
	}
	code := 7
	session.Status = SessionClosed
	session.ExitCode = &code
	if got := session.StatusLabel(); got != "Exited 7" {
		t.Fatalf("status = %q", got)
	}
}

func TestTabTitlePrefersCustomName(t *testing.T) {
	session := Session{Title: "Shell"}
	for _, tc := range []struct{ custom, want string }{
		{"", "Shell"},
		{"  ", "Shell"},
		{" 部署终端 ", "部署终端"},
	} {
		session.CustomTitle = tc.custom
		if got := session.TabTitle(); got != tc.want {
			t.Errorf("custom title %q: got %q, want %q", tc.custom, got, tc.want)
		}
	}
}

func TestSessionCapabilities(t *testing.T) {
	for _, tc := range []struct {
		session    Session
		terminal   bool
		restorable bool
	}{
		{Session{HostID: "ssh"}, true, true},
		{Session{HostID: "saved-vnc", Desktop: ProtocolVNC}, false, true},
		{Session{HostID: "saved-rdp", Desktop: ProtocolRDP}, false, true},
		{Session{Desktop: DesktopProxmox}, false, false},
		{Session{Kind: SessionProxmox}, false, false},
		{Session{Kind: SessionProxmoxConsole}, false, false},
		{Session{Kind: SessionDatabase}, false, false},
	} {
		if tc.session.IsTerminal() != tc.terminal || tc.session.Restorable() != tc.restorable {
			t.Errorf("unexpected capabilities for %+v", tc.session)
		}
	}
}
