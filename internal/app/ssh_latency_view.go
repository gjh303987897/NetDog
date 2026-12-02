package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	sshTransport "netdog/internal/transport/ssh"
)

func (a *App) terminalViewport(c *ui.Context, id string, content func()) {
	ui.Column(c.Key("terminal-viewport")).Grow(1).Shrink(1).FillWidth().MinWidth(0).MinHeight(0).Children(func() {
		content()
		latency := a.Settings.TerminalTelemetry.Shows(domain.TerminalMetricLatency)
		if latency {
			a.sshLatencyView(c, id)
		}
		a.terminalTelemetryView(c, id, latency)
	})
}

func (a *App) sshLatencyView(c *ui.Context, id string) {
	s := a.sshSessions[id]
	if s == nil || len(s.latency) == 0 {
		return
	}
	connected := a.sessionConns[id] != nil
	last := len(s.latency) - 1
	ui.Row(c.Key("ssh-latency")).Absolute().Top(4).Left(8).Right(8).ZIndex(1).PassThrough().
		Height(28).Gap(6).Justify(ui.End).AlignItems(ui.Center).Children(func() {
		if last > 0 {
			ui.ScrollHorizontal(c.Key("ssh-latency-hops")).Label(a.T("SSH jump host latency")).
				Width(float32(last*124 - 6)).MinWidth(0).Shrink(1).Height(28).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Height(28).Children(func() {
					for i := range last {
						role := a.T("Jump %d", i+1)
						if last == 1 {
							role = a.T("Jump host")
						}
						a.sshLatencyChip(c.Key(i), role, s.route[i].Label, s.latency[i], connected, 118)
					}
				})
			})
		}
		role := "Target"
		if last == 0 {
			role = "SSH"
		}
		a.sshLatencyChip(c.Key("ssh-latency-target"), a.T(role), s.route[last].Label, s.latency[last], connected, 107)
	})
}

func (a *App) sshLatencyChip(c *ui.Context, role, name string, sample sshTransport.LatencySample, connected bool, width float32) {
	t := c.Theme()
	color := t.TextMuted
	value := "—"
	detail := a.T("Measuring SSH latency")
	strength := 0
	switch {
	case !connected, sample.State == sshTransport.LatencyUnavailable:
		detail = a.T("SSH latency unavailable")
	case sample.State == sshTransport.LatencyMeasured:
		value = a.T("%d ms", sample.RTT.Round(time.Millisecond).Milliseconds())
		if sample.RTT < time.Millisecond {
			value = a.T("<1 ms")
		}
		detail = value
		switch {
		case sample.RTT < 80*time.Millisecond:
			color, strength = t.Success, 3
		case sample.RTT < 200*time.Millisecond:
			color, strength = t.Warning, 2
		default:
			color, strength = t.Danger, 1
		}
	}
	label := role + " · " + detail
	if name != "" {
		label = role + " · " + name + " · " + detail
	}
	ui.Row(c).Role(ui.RoleGroup).Label(label).Tooltip(label).Width(width).Shrink(0).Height(24).Gap(5).
		AlignItems(ui.Center).PaddingX(7).Radius(12).Border(1, t.Border).
		Background(t.Background).Children(func() {
		ui.Row(c).Gap(1).AlignItems(ui.End).Shrink(0).AccessHidden(true).Children(func() {
			for i, height := range []float32{4, 7, 10} {
				fill := t.Border.Mix(t.TextMuted, 0.35)
				if i < strength {
					fill = color
				}
				ui.Box(c).Size(2.5, height).Radius(1).Background(fill)
			}
		})
		ui.Text(c, role).FontSize(11).TextColor(t.TextMuted).SingleLine().Grow(1).MinWidth(0).AccessHidden(true)
		ui.Text(c, value).Font("monospace").FontSize(11).Bold().SingleLine().Shrink(0).AccessHidden(true)
	})
}
