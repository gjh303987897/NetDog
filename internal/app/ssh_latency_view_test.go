package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	sshTransport "netdog/internal/transport/ssh"
)

func TestSSHLatencyKeepsTargetVisibleInNarrowTerminal(t *testing.T) {
	a := newTestApp()
	a.Settings.Language = domain.LanguageEnglish
	a.sessionConns["one"] = &sshTransport.Conn{}
	a.sshSessions["one"] = &sshSession{
		route: []domain.Host{{Label: "Cloud"}, {Label: "Office"}, {Label: "Compute"}},
		latency: []sshTransport.LatencySample{
			{State: sshTransport.LatencyMeasured, RTT: 25 * time.Millisecond},
			{State: sshTransport.LatencyUnavailable},
			{State: sshTransport.LatencyMeasured, RTT: 231 * time.Millisecond},
		},
	}
	view := func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			a.sshLatencyView(c, "one")
			ui.Box(c).Grow(1).FillWidth().Label("Terminal output").Role(ui.RoleGroup)
		})
	}
	tt := ui.NewTester(view, 250, 400)
	label := "Target · Compute · 231 ms"
	target, visible := tt.Find(label)
	pane, _ := tt.Find("Terminal output")
	if !visible || target.X+target.W > 250 || target.Y+target.H > pane.Y || target.X < 125 {
		t.Fatalf("target badge should be visible above the right edge of output: badge=%+v pane=%+v", target, pane)
	}
	tt = ui.NewTester(view, 560, 400)
	if _, ok := tt.Find("Jump 1 · Cloud · 25 ms"); !ok {
		t.Fatal("first jump latency is missing")
	}
	if _, ok := tt.Find("Jump 2 · Office · SSH latency unavailable"); !ok {
		t.Fatal("jump timeout state is missing")
	}
	delete(a.sessionConns, "one")
	tt.Frame()
	if _, visible := tt.Find(label); visible {
		t.Fatal("disconnected terminal still shows a stale measurement")
	}
	if _, ok := tt.Find("Target · Compute · SSH latency unavailable"); !ok {
		t.Fatal("target did not indicate unavailable latency")
	}
	a.sessionConns["one"] = &sshTransport.Conn{}
	session := a.sshSessions["one"]
	session.route, session.latency = session.route[2:], session.latency[2:]
	tt.Frame()
	if _, ok := tt.Find("SSH · Compute · 231 ms"); !ok {
		t.Fatal("direct connection did not show the SSH latency")
	}
	if _, ok := tt.Find("SSH jump host latency"); ok {
		t.Fatal("direct connection showed a jump host")
	}
}
