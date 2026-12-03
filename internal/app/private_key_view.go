package app

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netdog/internal/deviceauth"
	"netdog/internal/deviceauth/platformauth"
	"netdog/internal/domain"
)

const (
	privateKeyVerificationTimeout = 2 * time.Minute
	privateKeyFocusTimeout        = 5 * time.Second
	privateKeyViewTimeout         = 30 * time.Second
)

type privateKeyView struct {
	keyID, sealed string
	cancel        context.CancelFunc
	verifiedUntil time.Time
	hideAt        time.Time
	status        string
	body          []byte
	timer         *time.Timer
}

// ObservePrivateKeyView binds the viewer to the one window that can show it.
// An OS prompt may take focus, so only an already revealed key is closed on
// blur. A returned verification cannot display anything while inactive.
func (a *App) ObservePrivateKeyView() {
	if a.Window == nil || !deviceauth.Supported() {
		return
	}
	win := a.Window
	hideRevealed := func() {
		if a.privateKeyView != nil && a.privateKeyView.body != nil {
			a.closePrivateKeyView()
		}
	}
	win.OnBlur(func() { a.update(hideRevealed) })
	win.OnHide(func() { a.update(a.closePrivateKeyView) })
	offInactive := mygo.App.OnDidResignActive(func() {
		a.update(func() {
			a.privateKeyInactive = true
			hideRevealed()
		})
	})
	offActive := mygo.App.OnDidBecomeActive(func() {
		a.update(func() { a.privateKeyInactive = false })
	})
	offSuspend := mygo.Power.OnSuspend(func() {
		a.update(func() {
			a.privateKeySuspended = true
			hideRevealed()
		})
	})
	offResume := mygo.Power.OnResume(func() {
		a.update(func() { a.privateKeySuspended = false })
	})
	win.OnClosed(func() {
		offInactive()
		offActive()
		offSuspend()
		offResume()
	})
}

func (a *App) canViewPrivateKey(key domain.SSHKey) bool {
	return deviceauth.Supported() && key.PrivateKey != "" && a.Window != nil
}

func (a *App) privateKeyViewButton(c *ui.Context, key domain.SSHKey) {
	if !a.canViewPrivateKey(key) {
		return
	}
	button := ui.Button(c, a.T("View private key"))
	if a.mobile != nil {
		button.MinHeight(44)
	}
	if button.Clicked() {
		a.beginPrivateKeyView(key)
		c.Invalidate()
	}
}

func (a *App) beginPrivateKeyView(key domain.SSHKey) {
	if a.privateKeyView != nil || a.keyUnlockClosed || !a.canViewPrivateKey(key) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), privateKeyVerificationTimeout)
	req := &privateKeyView{keyID: key.ID, sealed: key.PrivateKey, cancel: cancel}
	a.privateKeyView = req
	window := a.Window.NativeHandle()
	reason := a.T("Verify your identity to view a NetDog private key.")
	cancelLabel := a.T("Cancel")
	go func() {
		defer cancel()
		err := deviceauth.Verify(ctx, window, reason, cancelLabel)
		if err == nil {
			err = ctx.Err()
		}
		a.update(func() { a.finishPrivateKeyVerification(req, err, time.Now()) })
	}()
}

func (a *App) finishPrivateKeyVerification(req *privateKeyView, err error, now time.Time) {
	if a.privateKeyView != req || a.keyUnlockClosed {
		return
	}
	switch {
	case errors.Is(err, errors.ErrUnsupported):
		req.status = "System identity verification is unavailable on this device."
	case err != nil:
		req.status = "Identity verification did not complete. The private key is hidden."
	default:
		// The result can arrive before the OS prompt hands the window back.
		req.verifiedUntil = now.Add(privateKeyFocusTimeout)
		a.expirePrivateKeyView(req, privateKeyFocusTimeout)
	}
}

func (a *App) expirePrivateKeyView(req *privateKeyView, after time.Duration) {
	if req.timer != nil {
		req.timer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(after, func() {
		a.update(func() {
			if a.privateKeyView == req && req.timer == timer {
				a.closePrivateKeyView()
			}
		})
	})
	req.timer = timer
}

func (a *App) preparePrivateKeyView(foreground bool, now time.Time) {
	req := a.privateKeyView
	if req == nil {
		return
	}
	key, found := a.savedKey(req.keyID)
	if !found || key.PrivateKey != req.sealed || (req.body != nil && (!foreground || !now.Before(req.hideAt))) {
		a.closePrivateKeyView()
		return
	}
	if req.verifiedUntil.IsZero() {
		return
	}
	if !now.Before(req.verifiedUntil) {
		a.closePrivateKeyView()
		return
	}
	if !foreground {
		return
	}
	req.verifiedUntil = time.Time{}
	// Open only the vault's encryption layer. The SSH file's own passphrase
	// protection and formatting are kept exactly as saved.
	body, err := a.openKeySecret(key.PrivateKey)
	if err != nil || body == "" {
		req.status = "Could not open the saved private key."
		if req.timer != nil {
			req.timer.Stop()
			req.timer = nil
		}
		return
	}
	req.body = []byte(body)
	req.hideAt = now.Add(privateKeyViewTimeout)
	a.expirePrivateKeyView(req, privateKeyViewTimeout)
}

func (a *App) closePrivateKeyView() {
	req := a.privateKeyView
	if req == nil {
		return
	}
	a.privateKeyView = nil
	req.cancel()
	if req.timer != nil {
		req.timer.Stop()
	}
	clear(req.body)
	req.body = nil
}

func (a *App) privateKeyDialog(c *ui.Context) {
	if a.privateKeyView == nil {
		return
	}
	foreground := !a.privateKeyInactive && !a.privateKeySuspended && a.Window != nil && a.Window.IsVisible() && a.Window.IsFocused()
	a.preparePrivateKeyView(foreground, time.Now())
	req := a.privateKeyView
	if req == nil {
		return
	}
	key, _ := a.savedKey(req.keyID)
	width, height := c.Size()
	open := true
	title := a.T("View private key")
	ui.Modal(c.Key("view-private-key"), &open, func() {
		ui.Column(c).Width(580).MaxWidth(max(180, width-36)).Gap(10).Children(func() {
			ui.Text(c, title).FontSize(20).Bold()
			ui.Text(c, key.DisplayName()).SingleLine()
			buttonLabel := "Close"
			switch {
			case req.body != nil:
				ui.Text(c, a.T("This private key hides automatically after 30 seconds.")).TextColor(c.Theme().TextMuted)
				a.privateKeyText(c, req, max(80, min(height-210, 370)))
			case req.status != "":
				ui.Text(c, a.T(req.status)).TextColor(c.Theme().TextMuted)
			default:
				ui.Text(c, a.T("Waiting for system identity verification…")).TextColor(c.Theme().TextMuted)
				buttonLabel = "Cancel"
			}
			ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
				if ui.Button(c, a.T(buttonLabel)).MinHeight(44).Clicked() {
					open = false
				}
			})
		})
	}).Label(title)
	if !open {
		a.closePrivateKeyView()
		c.Invalidate()
	}
}

func (a *App) privateKeyText(c *ui.Context, req *privateKeyView, height float32) {
	t := c.Theme()
	if a.mobile == nil {
		ui.Scroll(c).FillWidth().Height(height).Padding(8).Background(t.Background).Children(func() {
			ui.Text(c, string(req.body)).Font("monospace").FontSize(12)
		})
		return
	}

	// Hold the native view until it leaves the UI tree. On mobile, deactivation
	// can arrive too late for the Go renderer to paint another frame, so the
	// native view also erases its text directly from the platform callback.
	panel := ui.Box(c.Key("private-key-text").Key(req)).FillWidth().Height(height)
	view := *ui.Local(panel, "view", func() platformauth.PrivateKeyText {
		view, err := platformauth.NewPrivateKeyText()
		if err != nil {
			return nil
		}
		if err := view.Show(string(req.body), mobileGlassRGB(t.Text), mobileGlassRGB(t.Background)); err != nil {
			_ = view.Close()
			return nil
		}
		return view
	})
	panel.Children(func() {
		if view == nil {
			ui.Text(c, a.T("Could not display the private key.")).TextColor(t.Danger)
			return
		}
		ui.NativeView(c, view).Fill()
	})
}
