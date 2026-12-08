package app

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/i18n"
	sshTransport "netdog/internal/transport/ssh"
)

// A request belongs to one handshake. The SSH worker waits on its result or
// connection context while the view owns the controls and their state.
type sshHostTrustRequest struct {
	sshTransport.HostKeyChallenge
	ctx       context.Context
	cancel    context.CancelFunc
	sessionID string
	id        uint64
	answer    chan bool
}

func (a *App) approveHostKey(ctx context.Context, key sshTransport.HostKeyChallenge) error {
	return a.requestHostTrust(ctx, "", key)
}

func (a *App) requestHostTrust(ctx context.Context, sessionID string, key sshTransport.HostKeyChallenge) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	request := &sshHostTrustRequest{
		HostKeyChallenge: key, ctx: ctx, cancel: cancel, sessionID: sessionID,
		id: a.nextSession.Add(1), answer: make(chan bool, 1),
	}
	a.update(func() {
		if ctx.Err() != nil || a.keyUnlockClosed {
			cancel()
			return
		}
		a.hostTrustQueue = append(a.hostTrustQueue, request)
	})
	defer a.update(func() { a.removeHostTrustRequest(request) })
	select {
	case <-ctx.Done():
		return ctx.Err()
	case trust := <-request.answer:
		if err := ctx.Err(); err != nil {
			return err
		}
		if trust {
			return nil
		}
		return sshTransport.ErrHostKeyRejected
	}
}

func (a *App) removeHostTrustRequest(request *sshHostTrustRequest) bool {
	for i, item := range a.hostTrustQueue {
		if item == request {
			copy(a.hostTrustQueue[i:], a.hostTrustQueue[i+1:])
			a.hostTrustQueue[len(a.hostTrustQueue)-1] = nil
			a.hostTrustQueue = a.hostTrustQueue[:len(a.hostTrustQueue)-1]
			return true
		}
	}
	return false
}

func (a *App) answerHostTrust(c *ui.Context, request *sshHostTrustRequest, trust bool) {
	if a.removeHostTrustRequest(request) && request.ctx.Err() == nil {
		request.answer <- trust
	}
	c.Invalidate()
}

func (a *App) hostTrustForSession(id string) *sshHostTrustRequest {
	for _, request := range a.hostTrustQueue {
		if request.sessionID == id && request.ctx.Err() == nil {
			return request
		}
	}
	return nil
}

// Tunnels and sessions without a visible connection card use the same trust
// controls in an in-app dialog.
func (a *App) hostTrustView(c *ui.Context) bool {
	if a.inlineHostTrust || len(a.hostTrustQueue) == 0 {
		return false
	}
	request := a.hostTrustQueue[0]
	if request.ctx.Err() != nil {
		return false
	}
	open := true
	width, height := c.Size()
	top, right, bottom, left := c.SafeArea()
	modal := ui.Modal(c.Key("ssh-host-trust").Key(request.id), &open, func() {
		ui.Column(c).Width(460).MaxWidth(max(0, width-left-right-40)).MaxHeight(max(0, height-top-bottom-54)).
			MinHeight(0).Gap(12).Children(func() { a.sshHostTrustPrompt(c, request) })
	}).Label(a.T("Unknown host key"))
	confirmationIntro(c, modal)
	if !open {
		a.answerHostTrust(c, request, false)
	}
	return true
}

func (a *App) sshHostTrustPrompt(c *ui.Context, request *sshHostTrustRequest) {
	t := c.Theme()
	ui.Scroll(c.Key("host-key-details")).FillWidth().MinHeight(0).Shrink(1).MaxHeight(300).
		Label(a.T("Unknown host key")).Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Gap(9).Children(func() {
			ui.Row(c).FillWidth().Gap(9).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(28, 28).Shrink(0).Radius(7).Center().Background(t.Warning.Alpha(0.15)).Children(func() {
					ui.Icon(c, iconAlert).FontSize(16).TextColor(t.Warning).Role(ui.RoleNone)
				})
				ui.Text(c, a.T("Trust the key for %s?", request.Address)).Grow(1).MinWidth(0).FontSize(15).Bold()
			})
			ui.Text(c, a.T("Compare this fingerprint with one from a trusted source before connecting.")).
				FontSize(12).TextColor(t.TextMuted)
			ui.Column(c).FillWidth().MinWidth(0).Gap(4).Padding(8, 10).Radius(7).Background(t.Surface).Border(1, t.Border).Children(func() {
				ui.Text(c, request.KeyType).Font("monospace").FontSize(11).TextColor(t.TextMuted)
				ui.Text(c, request.Fingerprint).FillWidth().MinWidth(0).Font("monospace").FontSize(12).Selectable()
				if a.sshConnectionButton(c.Key("copy"), a.T("Copy fingerprint"), false).AlignSelf(ui.End).Clicked() {
					c.WriteClipboard(request.Fingerprint)
					a.setNotice(notificationSuccess, i18n.M("Fingerprint copied"))
				}
			})
		})
	})
	ui.Row(c).FillWidth().Wrap().Gap(8).Justify(ui.End).AlignItems(ui.Center).Shrink(0).Children(func() {
		if deadline, ok := request.ctx.Deadline(); ok {
			if remaining := deadline.Sub(c.Now()); remaining > 0 {
				seconds := int((remaining-1)/time.Second) + 1
				ui.Text(c, a.T("Times out in %d s", seconds)).Grow(1).FontSize(11).TextColor(t.TextMuted)
				c.After(remaining - time.Duration(seconds-1)*time.Second)
			}
		}
		if a.sshConnectionButton(c.Key("cancel"), a.T("Cancel"), false).Clicked() {
			a.answerHostTrust(c, request, false)
		}
		if a.sshConnectionButton(c.Key("trust"), a.T("Trust and connect"), true).Clicked() {
			a.answerHostTrust(c, request, true)
		}
	})
}
