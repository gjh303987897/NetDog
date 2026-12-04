package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/theme"
	sshTransport "netdog/internal/transport/ssh"
)

const (
	sshConnectionCardMotion = 200 * time.Millisecond
	sshConnectionFillMotion = 300 * time.Millisecond
	sshConnectionSecondWait = 320 * time.Millisecond
	sshConnectionTick       = 200 * time.Millisecond
)

// sshConnectionView owns the pane until an initial SSH connection either
// opens a terminal or is closed. Reconnection can keep showing scrollback.
func (a *App) sshConnectionView(c *ui.Context, tab domain.Session, colors theme.Palette, autoFocus bool) bool {
	s := a.sshSessions[tab.ID]
	if s == nil || s.connection == nil || len(s.route) == 0 {
		return false
	}
	c = c.Key(tab.ID).Key("ssh-connection")
	p := s.connection
	hop := min(max(1, p.Hop), len(s.route))
	pending := s.dial != nil
	trust := a.hostTrustForSession(tab.ID)
	reducedMotion := c.Preferences().ReduceMotion
	t := c.Theme()
	surface := ui.Column(c).Fill().MinHeight(0).Background(colors.Panel).Padding(12).Center()
	if !reducedMotion {
		// The exit contains only the connection card. The new terminal can
		// receive focus and size its PTY as soon as it is attached.
		surface.ZIndex(1).Transition(ui.ElementTransition{Exit: &ui.Motion{}, ExitDuration: 150 * time.Millisecond})
	}
	retry := func() {
		a.dialSSHSession(tab.ID, s, false)
		c.Invalidate()
	}
	retryFromKeyboard := false
	if a.mobile == nil {
		a.terminalFocus(surface.Focusable().FocusRing(false), tab.ID, autoFocus)
		retryFromKeyboard = !pending && surface.Focused() && surface.Shortcut(0, ui.KeyEnter)
	}
	surface.Children(func() {
		border := colors.PanelRaised.Mix(t.Text, 0.12)
		if c.Preferences().HighContrast {
			border = t.Border
		}
		card := ui.Column(c.Key("card")).Width(540).MaxWidthPercent(100).MaxHeightPercent(100).MinHeight(0).
			Padding(16).Gap(12).Radius(12).Background(colors.PanelRaised).Border(1, border).
			Shadow(0, 12, 26, -4, ui.RGBA(0, 0, 0, 0.20)).Role(ui.RoleGroup).Label(a.T("SSH connection progress"))
		if !reducedMotion {
			card.Transition(ui.ElementTransition{Position: true, Height: true, Duration: sshConnectionCardMotion})
		}
		card.Children(func() {
			a.sshConnectionHeading(c, tab.ID, s.route, hop, p, pending, trust != nil)
			if trust != nil {
				a.inlineHostTrust = true
				a.sshHostTrustPrompt(c.Key("host-trust").Key(trust.id), trust)
				return
			}
			a.sshConnectionSteps(c.Key(p), p.Stage, hop, len(s.route), pending)
			if pending {
				a.sshConnectionStatus(c, p)
			} else {
				a.sshConnectionFailure(c, tab.Error)
			}
			if p.showLogs {
				a.sshConnectionLogs(c, p, tab.Error)
			}
			if !pending {
				a.sshConnectionRecovery(c, tab.ID, retry)
			}
		})
	})
	if retryFromKeyboard {
		retry()
	}
	return true
}

func (a *App) sshConnectionHeading(c *ui.Context, id string, route []domain.Host, hop int, p *sshConnectionProgress, pending, awaitingTrust bool) {
	t := c.Theme()
	target, current := route[len(route)-1], route[hop-1]
	ui.Row(c.Key("heading")).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Row(c.Key("host")).Grow(1).Basis(152).MinWidth(0).AlignItems(ui.Center).Gap(10).Children(func() {
			hostIconBadge(c, savedHostIcon(target))
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				name := target.Label
				size := float32(16)
				if len(route) > 1 {
					name = a.T("Hop %d of %d: %s", hop, len(route), current.Label)
					size = 12
				}
				ui.Text(c, name).FontSize(size).FontWeight(600).SingleLine().Ellipsis("…").Tooltip(name)
				address := "SSH " + sshEndpoint(current)
				ui.Text(c, address).Font("monospace").FontSize(10).TextColor(t.TextMuted).
					SingleLine().Ellipsis("…").Tooltip(address)
			})
		})
		ui.Row(c.Key("actions")).Gap(8).Shrink(0).Children(func() {
			logs := a.T("Show logs")
			if p.showLogs {
				logs = a.T("Hide logs")
			}
			if !awaitingTrust && a.sshConnectionButton(c.Key("logs"), logs, false).Expanded(p.showLogs).Clicked() {
				p.showLogs = !p.showLogs
				c.Invalidate()
			}
			if pending && a.sshConnectionButton(c.Key("close"), a.T("Close"), false).Clicked() {
				a.closePane(id)
			}
		})
	})
}

func (a *App) sshConnectionButton(c *ui.Context, label string, primary bool) ui.Element {
	height := float32(28)
	if a.mobile != nil {
		height = 44
	}
	if primary {
		return ui.PrimaryButton(c, label).MinHeight(height).Padding(4, 12).FontSize(11).Radius(6)
	}
	return ui.Button(c, label).MinHeight(height).Padding(4, 12).FontSize(11).Radius(6)
}

type sshConnectionMotion struct {
	value      float32
	nextTick   time.Time
	secondFrom time.Time
}

func (a *App) sshConnectionSteps(c *ui.Context, stage sshTransport.TerminalStage, hop, total int, pending bool) {
	t := c.Theme()
	row := ui.Row(c.Key("stages")).FillWidth().Gap(12).AlignItems(ui.Center).Shrink(0)
	motion := ui.Local(row, "progress", func() sshConnectionMotion { return sshConnectionMotion{} })
	first, second := motion.segments(c, stage, hop, total, pending)
	ink := t.Accent
	if !pending {
		ink = t.Danger
	}
	row.Children(func() {
		a.sshConnectionTile(c.Key("network"), iconPlug, "TCP connection", ink, true, false)
		a.sshConnectionBar(c.Key("first"), "TCP connection", first, ink)
		a.sshConnectionTile(c.Key("auth"), nil, "SSH authentication", ink, first >= 100, false)
		a.sshConnectionBar(c.Key("second"), "SSH authentication", second, ink)
		a.sshConnectionTile(c.Key("terminal"), iconTerminal, "Remote terminal", ink, !pending, pending)
	})
}

// The displayed progress advances between real SSH events and never reaches
// completion while the attempt is pending. Its timer only runs in a visible view.
func (m *sshConnectionMotion) segments(c *ui.Context, stage sshTransport.TerminalStage, hop, total int, pending bool) (first, second float32) {
	if !pending {
		return 100, 100
	}
	phase := float32(0)
	switch stage {
	case sshTransport.TerminalHandshaking:
		phase = 0.5
	case sshTransport.TerminalAuthenticated:
		phase = 0.85
	case sshTransport.TerminalOpeningShell:
		phase = 1
	}
	base := 10 + 80*(float32(hop-1)+phase)/float32(total)
	if c.Preferences().ReduceMotion {
		m.nextTick, m.secondFrom = time.Time{}, time.Time{}
		return min(100, base*2), max(0, (base-50)*2)
	}
	const limit = 95
	now := c.Now()
	if m.nextTick.IsZero() {
		m.nextTick = now.Add(sshConnectionTick)
	}
	m.value = max(m.value, base)
	for !now.Before(m.nextTick) && m.value < limit {
		m.value = min(limit, m.value+max(1, (limit-m.value)*0.15))
		m.nextTick = m.nextTick.Add(sshConnectionTick)
	}
	if m.value < limit {
		c.After(m.nextTick.Sub(now))
	}
	first = min(100, m.value*2)
	if m.value > 50 {
		if m.secondFrom.IsZero() {
			m.secondFrom = now.Add(sshConnectionSecondWait)
		}
		if wait := m.secondFrom.Sub(now); wait > 0 {
			c.After(wait)
		} else {
			second = (m.value - 50) * 2
		}
	}
	return first, second
}

func (a *App) sshConnectionTile(c *ui.Context, icon *ui.SVG, label string, ink ui.Color, highlighted, spinning bool) {
	t := c.Theme()
	fill, color := t.Surface, t.TextMuted
	if highlighted {
		fill, color = t.Background.Mix(ink, 0.15), ink
	}
	tile := ui.Box(c).Size(28, 28).Shrink(0).Radius(6).Center().Background(fill).Tooltip(a.T(label))
	if !c.Preferences().ReduceMotion {
		tile.Transition(ui.ElementTransition{Colors: true, Duration: sshConnectionCardMotion})
	}
	tile.Children(func() {
		switch {
		case spinning && !c.Preferences().ReduceMotion:
			sshConnectionSpinner(c, 14, color)
		case icon == nil:
			ui.Box(c).Size(14, 14).Role(ui.RoleNone).Draw(func(p *ui.Painter, r ui.Rect) {
				var fingerprint ui.Path
				fingerprint.MoveTo(2, 6).CubeTo(2, 0, 12, 0, 12, 6)
				fingerprint.MoveTo(2, 9).CubeTo(5, 9, 3, 4, 7, 4).CubeTo(11, 4, 8, 10, 12, 10)
				fingerprint.MoveTo(4, 12).CubeTo(6, 11, 7, 9, 7, 7)
				fingerprint.MoveTo(8, 12).QuadTo(9, 13, 11, 13)
				p.Transform(ui.Translation(r.X, r.Y), 0, 0, func() { p.StrokePath(&fingerprint, 1.25, color) })
			})
		default:
			ui.Icon(c, icon).FontSize(14).TextColor(color).Role(ui.RoleNone)
		}
	})
}

func sshConnectionSpinner(c *ui.Context, size float32, color ui.Color) {
	ui.Box(c).Size(size, size).Shrink(0).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		const turn = time.Second
		degrees := 360 * float32(p.Now().UnixNano()%int64(turn)) / float32(turn)
		p.After(time.Second / 60)
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		radius := r.W / 2.7
		bend := radius * 0.5523 // Cubic approximation of a quarter circle.
		var arc ui.Path
		arc.MoveTo(cx, cy-radius).
			CubeTo(cx+bend, cy-radius, cx+radius, cy-bend, cx+radius, cy).
			CubeTo(cx+radius, cy+bend, cx+bend, cy+radius, cx, cy+radius).
			CubeTo(cx-bend, cy+radius, cx-radius, cy+bend, cx-radius, cy)
		p.Transform(ui.Rotation(degrees), cx, cy, func() { p.StrokePath(&arc, 1.5, color) })
	})
}

func (a *App) sshConnectionBar(c *ui.Context, label string, value float32, color ui.Color) {
	t := c.Theme()
	track := ui.Box(c).Grow(1).Basis(0).MinWidth(0).Height(5).Radius(2.5).
		Background(t.Border.Mix(t.Background, 0.25)).Clip().Role(ui.RoleProgress).Label(a.T(label))
	track.Range(0, 100, float64(value))
	width := track.Animate("fill", value, sshConnectionFillMotion)
	track.Children(func() {
		ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).WidthPercent(width).Radius(2.5).Background(color)
	})
}

func (a *App) sshConnectionStatus(c *ui.Context, p *sshConnectionProgress) {
	t := c.Theme()
	stage := "Connecting to the host…"
	switch p.Stage {
	case sshTransport.TerminalHandshaking, sshTransport.TerminalAuthenticated:
		stage = "Verifying host and authenticating…"
	case sshTransport.TerminalOpeningShell:
		stage = "Opening the remote terminal…"
	}
	ui.Row(c.Key("status")).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		if !c.Preferences().ReduceMotion {
			sshConnectionSpinner(c, 12, t.TextMuted)
		}
		ui.Text(c, a.T(stage)).Grow(1).MinWidth(0).FontSize(11).TextColor(t.TextMuted)
		if remaining := p.Deadline.Sub(c.Now()); remaining > 0 {
			seconds := int((remaining-1)/time.Second) + 1
			ui.Text(c, a.T("Times out in %d s", seconds)).FontSize(11).TextColor(t.TextMuted).Shrink(0)
			c.After(remaining - time.Duration(seconds-1)*time.Second)
		}
	})
}

func (a *App) sshConnectionFailure(c *ui.Context, message string) {
	t := c.Theme()
	ui.Column(c.Key("failure")).FillWidth().MinHeight(0).Gap(3).Children(func() {
		a.sshConnectionLogLine(c, a.T("Connection failed"), t.Danger, t.Danger)
		if message != "" {
			ui.Text(c, a.T(message)).FontSize(11).Selectable().TextColor(t.Danger)
		}
	})
}

func (a *App) sshConnectionRecovery(c *ui.Context, id string, retry func()) {
	ui.Row(c.Key("recovery")).FillWidth().Wrap().AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
		if a.mobile == nil {
			ui.Text(c, a.T("Press Enter to reconnect")).FontSize(11).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0)
		} else {
			ui.Spacer(c)
		}
		if a.sshConnectionButton(c.Key("close"), a.T("Close"), false).Clicked() {
			a.closePane(id)
		}
		if a.sshConnectionButton(c.Key("retry"), a.T("Retry SSH"), true).Clicked() {
			retry()
		}
	})
}

func (a *App) sshConnectionLogs(c *ui.Context, p *sshConnectionProgress, failure string) {
	t := c.Theme()
	ui.Scroll(c.Key("log-list")).FillWidth().MaxHeight(176).MinHeight(0).
		Radius(6).Background(t.Background).Border(1, t.Border).Label(a.T("SSH connection logs")).Children(func() {
		ui.Column(c).FillWidth().Padding(10, 12).Gap(4).Children(func() {
			for _, line := range p.logs {
				a.sshConnectionLogLine(c, line.Text(a.Locale()), t.Success, t.Text)
			}
			if failure != "" {
				a.sshConnectionLogLine(c, a.T(failure), t.Danger, t.Danger)
			}
		})
	})
}

func (a *App) sshConnectionLogLine(c *ui.Context, message string, dot, text ui.Color) {
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Start).Children(func() {
		ui.Box(c).Size(6, 6).Margin(5, 0, 0, 0).Shrink(0).Radius(3).Background(dot).AccessHidden(true)
		ui.Text(c, message).FontSize(12).Grow(1).MinWidth(0).Selectable().TextColor(text)
	})
}
