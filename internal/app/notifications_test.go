package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/i18n"
)

func TestNotificationAvoidsMobileNavigationAndExpires(t *testing.T) {
	a := New()
	a.MobileWindowOptions("android")
	const width, height = 390, 740
	tt := ui.NewTesterWith(a.View, width, height, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	tt.SetInsets(45, 12, 34, 8)
	nav, found := tt.Find("Hosts")
	if !found {
		t.Fatal("mobile navigation missing")
	}
	const message = "Added SSH hosts: 2"
	a.setNotice(notificationSuccess, i18n.M("Added SSH hosts: %d", 2))
	tt.Frame()
	closeButton, found := tt.Find("Dismiss notification")
	if !found || !tt.HasText(message) || closeButton.X+closeButton.W > width-12 ||
		closeButton.X < width-90 || closeButton.Y+closeButton.H > nav.Y || closeButton.Y < nav.Y-120 {
		t.Fatalf("notification not above the navigation at the right edge: close button %+v, navigation %+v", closeButton, nav)
	}
	if err := tt.Click("Hosts"); err != nil {
		t.Fatalf("notification blocked the navigation: %v", err)
	}
	tt.Advance(6 * time.Second)
	tt.Frame()
	if tt.HasText(message) {
		t.Fatal("the expired notification was presented again")
	}
	a.setNotice(notificationSuccess, i18n.M("Added SSH hosts: %d", 2))
	tt.Frame()
	if !tt.HasText(message) {
		t.Fatal("a new action with the same result did not show a notification")
	}
}

func TestNotificationMotionRespectsReducedMotion(t *testing.T) {
	for _, tc := range []struct {
		name    string
		reduced bool
	}{{"animated", false}, {"reduced", true}} {
		t.Run(tc.name, func(t *testing.T) {
			a := New()
			show := false
			tt := ui.NewTesterWith(func(c *ui.Context) {
				c.Root().Background(ui.Hex("#071227"))
				message := ""
				if show {
					message = "This pane is too small to split."
				}
				presentNotification(c, ui.Toast{ID: "test", Title: message, Type: notificationWarning}, nil)
				a.notificationViewport(c, 0)
			}, 640, 400, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: tc.reduced}})
			pixel := func() uint8 { return tt.Image().RGBAAt(410, 365).R }
			background := pixel()
			show = true
			tt.Frame()
			entering := pixel()
			tt.Advance(240 * time.Millisecond)
			settled := pixel()
			if settled <= background || (settled == entering) != tc.reduced {
				t.Fatalf("unexpected entrance pixels: before=%d first=%d settled=%d", background, entering, settled)
			}
			show = false
			tt.Frame()
			leaving := pixel()
			tt.Advance(170 * time.Millisecond)
			if pixel() != background || (leaving == background) != tc.reduced {
				t.Fatalf("unexpected exit pixels: before=%d first=%d settled=%d", background, leaving, pixel())
			}
		})
	}
}
