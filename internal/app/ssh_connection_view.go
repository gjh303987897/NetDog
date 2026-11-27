package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/theme"
	sshTransport "netdog/internal/transport/ssh"
)

// sshConnectionView owns the pane until an initial SSH connection either
// opens a terminal or is closed. Reconnection can keep showing scrollback.
func (a *App) sshConnectionView(c *ui.Context, tab domain.Session, colors theme.Palette, autoFocus bool) bool {
	s := a.sshSessions[tab.ID]
	if s == nil || s.connection == nil {
		return false
	}
	c = c.Key(tab.ID).Key("ssh-connection")
	p := s.connection
	host := s.route[len(s.route)-1]
	pending := s.dial != nil
	t := c.Theme()
	surface := ui.Column(c).Fill().MinHeight(0).Background(colors.Panel).Padding(12).Center()
	if a.mobile == nil {
		a.terminalFocus(surface.Focusable().FocusRing(false), tab.ID, autoFocus)
	}
	surface.Children(func() {
		ui.Column(c).FillWidth().MaxWidth(540).MaxHeightPercent(100).MinHeight(0).
			Padding(16).Gap(12).Radius(14).Background(colors.PanelRaised).Border(1, t.Border).
			Shadow(0, 8, 22, 0, ui.RGBA(0, 0, 0, 0.16)).
			Role(ui.RoleGroup).Label(a.T("SSH connection progress")).Children(func() {
			ui.Row(c.Key("heading")).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Row(c.Key("host")).Grow(1).Basis(174).MinWidth(0).AlignItems(ui.Center).Gap(9).Children(func() {
					hostIconBadge(c, savedHostIcon(host))
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, host.Label).FontSize(16).Bold().SingleLine().Tooltip(host.Label)
						address := "SSH " + sshEndpoint(host)
						ui.Text(c, address).FontSize(12).TextColor(t.TextMuted).SingleLine().Tooltip(address)
					})
				})
				ui.Row(c.Key("actions")).Gap(6).Shrink(0).Children(func() {
					height := float32(30)
					if a.mobile != nil {
						height = 44
					}
					logs := a.T("Show logs")
					if p.showLogs {
						logs = a.T("Hide logs")
					}
					if ui.Button(c.Key("logs"), logs).Height(height).Expanded(p.showLogs).Clicked() {
						p.showLogs = !p.showLogs
						c.Invalidate()
					}
					if ui.Button(c.Key("close"), a.T("Close")).Height(height).Clicked() {
						a.closePane(tab.ID)
					}
				})
			})
			a.sshConnectionSteps(c, p.Stage, pending, tab.Error != "")
			if pending {
				a.sshConnectionStatus(c, p, s.route)
			} else {
				ui.Row(c.Key("failure")).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Column(c).Grow(1).Basis(170).MinWidth(0).Gap(3).Children(func() {
						ui.Text(c, a.T("Connection failed")).Bold().TextColor(t.Danger)
						if tab.Error != "" {
							ui.Text(c, a.T(tab.Error)).FontSize(12).Selectable()
						}
					})
					height := float32(30)
					if a.mobile != nil {
						height = 44
					}
					if ui.PrimaryButton(c, a.T("Retry SSH")).Height(height).Shrink(0).Clicked() {
						a.dialSSHSession(tab.ID, s, false)
						c.Invalidate()
					}
				})
			}
			if p.showLogs {
				a.sshConnectionLogs(c, p)
			}
		})
	})
	return true
}

func (a *App) sshConnectionSteps(c *ui.Context, stage sshTransport.TerminalStage, pending, failed bool) {
	t := c.Theme()
	steps := []struct {
		stage sshTransport.TerminalStage
		icon  *ui.SVG
		label string
	}{
		{sshTransport.TerminalConnecting, iconPlug, "TCP connection"},
		{sshTransport.TerminalHandshaking, iconKeychain, "SSH authentication"},
		{sshTransport.TerminalOpeningShell, iconTerminal, "Remote terminal"},
	}
	ui.Row(c.Key("stages")).FillWidth().Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
		for i, step := range steps {
			color, background := t.TextMuted, t.Surface
			current := stage == step.stage
			if stage >= step.stage {
				color, background = t.Accent, t.Accent.Alpha(0.14)
			}
			if failed && current {
				color, background = t.Danger, t.Danger.Alpha(0.14)
			}
			tile := ui.Box(c.Key(i)).Size(30, 30).Shrink(0).Radius(8).Background(background).Center()
			tile.Children(func() {
				if pending && current && !c.Preferences().ReduceMotion {
					ui.Spinner(c).Size(16, 16).TextColor(color).Label(a.T(step.label))
				} else {
					ui.Icon(c, step.icon).FontSize(16).TextColor(color).Tooltip(a.T(step.label))
				}
			})
			if i < len(steps)-1 {
				value := float64(0)
				if stage > step.stage {
					value = 1
				}
				ui.Progress(c.Key(step.label), value).Grow(1).Basis(0).MinWidth(0).Height(5).
					TextColor(t.Accent).Label(a.T(step.label))
			}
		}
	})
}

func (a *App) sshConnectionStatus(c *ui.Context, p *sshConnectionProgress, route []domain.Host) {
	t := c.Theme()
	stage := "Connecting to the host…"
	switch p.Stage {
	case sshTransport.TerminalHandshaking, sshTransport.TerminalAuthenticated:
		stage = "Verifying host and authenticating…"
	case sshTransport.TerminalOpeningShell:
		stage = "Opening the remote terminal…"
	}
	ui.Row(c.Key("status")).FillWidth().Wrap().Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, a.T(stage)).Grow(1).FontSize(12).TextColor(t.TextMuted)
		if remaining := p.Deadline.Sub(c.Now()); remaining > 0 {
			seconds := int((remaining-1)/time.Second) + 1
			ui.Text(c, a.T("Times out in %d s", seconds)).FontSize(12).TextColor(t.TextMuted).Shrink(0)
			c.After(remaining - time.Duration(seconds-1)*time.Second)
		}
	})
	if len(route) > 1 {
		host := route[p.Hop-1]
		ui.Text(c.Key("hop"), a.T("Hop %d of %d · %s", p.Hop, len(route), sshEndpoint(host))).
			FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(0)
	}
}

func (a *App) sshConnectionLogs(c *ui.Context, p *sshConnectionProgress) {
	t := c.Theme()
	ui.Scroll(c.Key("log-list")).FillWidth().MaxHeight(132).MinHeight(0).
		Radius(8).Background(t.Background).Border(1, t.Border).Label(a.T("SSH connection logs")).Children(func() {
		ui.Column(c).FillWidth().Padding(8).Gap(5).Children(func() {
			for _, line := range p.logs {
				ui.Text(c, line.Text(a.Locale())).FillWidth().FontSize(12).Selectable()
			}
		})
	})
}
