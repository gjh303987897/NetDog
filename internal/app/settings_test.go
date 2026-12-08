package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/store"
)

func TestSettingsScrollAndSave(t *testing.T) {
	for _, tc := range []struct {
		name        string
		width       int
		height      int
		wheel       bool
		openSession bool
	}{
		{"mouse wheel", 1180, 760, true, false},
		{"mouse wheel with terminal", 860, 560, true, true},
		{"touchpad", 860, 560, false, false},
		{"touchpad with terminal", 1180, 760, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := New()
			s, err := store.Open(filepath.Join(t.TempDir(), "state"))
			if err != nil {
				t.Fatal(err)
			}
			app.store = s
			if tc.openSession {
				app.Sessions = []domain.Session{{ID: "existing", Title: "Existing terminal", Status: domain.SessionConnecting}}
				app.Active = "existing"
			}
			tt := ui.NewTester(app.View, tc.width, tc.height)
			if tc.openSession {
				showFullTerminalNavigation(t, tt, app)
			}
			nav, ok := tt.Find("Workspace navigation")
			if !ok {
				t.Fatal("workspace navigation is missing")
			}
			tt.Scroll(nav.X+nav.W/2, nav.Y+nav.H/2, 0, 10000)
			if err := tt.Click("Settings"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(2 * navigationDuration)
			const intro = "Application behavior is stored in the native vault file."
			top, ok := tt.Find(intro)
			if !ok || top.Y < 42 || top.Y+top.H >= float32(tc.height) {
				t.Fatal("settings did not open at the top")
			}
			scroll := func(delta float32) {
				// Include the blank space to the right of the settings form.
				x, y := float32(tc.width-40), float32(tc.height)/2
				if tc.wheel {
					tt.Wheel(x, y, 0, delta)
					tt.Advance(time.Second)
				} else {
					tt.Scroll(x, y, 0, delta)
				}
			}
			scroll(10000)
			after, ok := tt.Find(intro)
			if !ok || after.Y >= top.Y {
				t.Fatal("scrolling down did not move the settings content")
			}
			updates, ok := tt.Find("Check for updates")
			if !ok || updates.Y < 42 || updates.Y+updates.H >= float32(tc.height) {
				t.Fatalf("bottom settings remain outside the viewport: %+v", updates)
			}
			scroll(-10000)
			back, ok := tt.Find(intro)
			if !ok || back.Y != top.Y {
				t.Fatalf("scrolling up did not return to the top: %+v, expected %+v", back, top)
			}
			verify, ok := tt.Find("Verify SSH host keys")
			if !ok {
				t.Fatal("SSH host key setting is missing")
			}
			if verify.Y+verify.H >= float32(tc.height) {
				scroll(verify.Y - float32(tc.height)/2)
			}
			before := app.Settings.VerifyHostKeys
			if err := tt.Click("Verify SSH host keys"); err != nil {
				t.Fatal(err)
			}
			if app.Settings.VerifyHostKeys == before {
				t.Fatal("settings controls do not respond after scrolling")
			}
			saved, _, err := s.Load()
			if err != nil || saved.Settings.VerifyHostKeys != app.Settings.VerifyHostKeys {
				t.Fatalf("settings change was not saved: %v", err)
			}
			if tc.openSession && (len(app.Sessions) != 1 || app.Active != "existing") {
				t.Fatal("settings scrolling changed the terminal session")
			}
		})
	}
}
