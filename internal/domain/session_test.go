package domain

import "testing"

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
