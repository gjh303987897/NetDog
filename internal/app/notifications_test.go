package app

import (
	"image"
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
	tt.Advance(3*time.Second - time.Millisecond)
	if !tt.HasText(message) {
		t.Fatal("notification disappeared before three seconds")
	}
	tt.Advance(time.Millisecond)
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
			const width, height = 640, 400
			const message = "This pane is too small to split."
			a := New()
			show := false
			actions := 0
			tt := ui.NewTesterWith(func(c *ui.Context) {
				c.Root().Background(ui.Hex("#071227"))
				toast := ui.Toast{ID: "test", Type: notificationWarning}
				if show {
					toast.Title = message
					toast.Action = "Open in new tab"
					toast.OnAction = func() { actions++ }
				}
				presentNotification(c, toast, nil)
				a.notificationViewport(c, 0)
			}, width, height, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: tc.reduced}})
			cardPixels := func() image.Rectangle {
				img := tt.Image()
				bounds := image.Rectangle{}
				for y := range height {
					for x := range width {
						if img.RGBAAt(x, y).R > 110 {
							bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
						}
					}
				}
				return bounds
			}
			show = true
			tt.Frame()
			first := cardPixels()
			tt.Advance(95 * time.Millisecond)
			entering := cardPixels()
			tt.Advance(155 * time.Millisecond)
			settled := cardPixels()
			if settled.Empty() {
				t.Fatal("notification did not settle onscreen")
			}
			if tc.reduced {
				if first != settled || entering != settled {
					t.Fatalf("Reduce Motion animated the entrance: first=%v mid=%v settled=%v", first, entering, settled)
				}
			} else if !first.Empty() || entering.Empty() || entering.Min.X <= settled.Min.X || entering.Min.Y != settled.Min.Y {
				t.Fatalf("expected a horizontal slide from offscreen: first=%v mid=%v settled=%v", first, entering, settled)
			}

			// A toast closes on the deadline even while the pointer is over it.
			action, found := tt.Find("Open in new tab")
			if !found {
				t.Fatal("notification action missing")
			}
			x, y := action.X+action.W/2, action.Y+action.H/2
			tt.Move(x, y)
			tt.Advance(3*time.Second - 251*time.Millisecond)
			if !tt.HasText(message) {
				t.Fatal("action notification expired early")
			}
			tt.Advance(time.Millisecond)
			if _, found := tt.Find("Open in new tab"); found && tc.reduced {
				t.Fatal("Reduce Motion left the action onscreen")
			}
			tt.ClickAt(x, y)
			if actions != 0 {
				t.Fatal("expired notification still accepts input")
			}
			tt.Advance(310 * time.Millisecond)
			falling := cardPixels()
			if tc.reduced {
				if !falling.Empty() {
					t.Fatalf("Reduce Motion animated the exit: %v", falling)
				}
			} else if falling.Empty() || falling.Max.Y <= settled.Max.Y || falling == settled {
				t.Fatalf("shards did not fall below the card: card=%v shards=%v", settled, falling)
			}
			tt.Advance(400 * time.Millisecond)
			if pixels := cardPixels(); !pixels.Empty() || tt.HasText(message) || tt.FramePending() {
				t.Fatalf("notification did not clear completely: %v", pixels)
			}
		})
	}
}
