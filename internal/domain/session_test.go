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
