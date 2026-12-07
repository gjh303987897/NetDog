package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	sshTransport "netdog/internal/transport/ssh"
)

func (a *App) sshLatencyValue(rtt time.Duration) string {
	if rtt < time.Millisecond {
		return a.T("<1 ms")
	}
	return a.T("%d ms", rtt.Round(time.Millisecond).Milliseconds())
}

func (a *App) sshLatencyItems(c *ui.Context, s *sshSession, connected bool) {
	last := len(s.latency) - 1
	role := "Target"
	if last == 0 {
		role = "SSH"
	}
	a.sshLatencyItem(c.Key("ssh-latency-target"), a.T(role), s.route[last].Label, s.latency[last], connected)
	for i := range last {
		label := a.T("Jump %d", i+1)
		if last == 1 {
			label = a.T("Jump host")
		}
		a.sshLatencyItem(c.Key(i), label, s.route[i].Label, s.latency[i], connected)
	}
}

func (a *App) sshLatencyItem(c *ui.Context, role, name string, sample sshTransport.LatencySample, connected bool) {
	t := c.Theme()
	color := t.TextMuted
	value := "—"
	detail := a.T("Measuring SSH latency")
	strength := 0
	switch {
	case !connected, sample.State == sshTransport.LatencyUnavailable:
		detail = a.T("SSH latency unavailable")
	case sample.State == sshTransport.LatencyMeasured:
		value = a.sshLatencyValue(sample.RTT)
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
	terminalMetricItem(c, label, role, value, func() {
		ui.Row(c).Gap(1).AlignItems(ui.End).Shrink(0).AccessHidden(true).Children(func() {
			for i, height := range []float32{4, 7, 10} {
				fill := t.Border.Mix(t.TextMuted, 0.35)
				if i < strength {
					fill = color
				}
				ui.Box(c).Size(2.5, height).Radius(1).Background(fill)
			}
		})
	}).Tooltip(label)
}
