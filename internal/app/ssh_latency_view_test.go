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
	session := &sshSession{
		route: []domain.Host{{Label: "Cloud"}, {Label: "Office"}, {Label: "Compute"}},
		latency: []sshTransport.LatencySample{
			{State: sshTransport.LatencyMeasured, RTT: 25 * time.Millisecond},
			{State: sshTransport.LatencyUnavailable},
			{State: sshTransport.LatencyMeasured, RTT: 231 * time.Millisecond},
		},
	}
	clicked := false
	view := func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			terminalViewport(c, func() {
				if ui.ButtonBase(c).Fill().Label("Terminal output").Clicked() {
					clicked = true
				}
				a.terminalConnectionOverlay(c, "one")
			})
		})
	}
	tt := ui.NewTester(view, 250, 400)
	pane, ok := tt.Find("Terminal output")
	if !ok {
		t.Fatal("terminal output is missing")
	}
	a.sshSessions["one"] = session
	tt.Frame()
	if paneAfter, _ := tt.Find("Terminal output"); paneAfter != pane {
		t.Fatalf("latency changed terminal bounds from %+v to %+v", pane, paneAfter)
	}
	label := "Target · Compute · 231 ms"
	target, visible := tt.Find(label)
	group, grouped := tt.Find("Terminal metrics")
	if !visible || !grouped || group.X+group.W != pane.X+pane.W-8 || target.X < group.X || target.Y <= pane.Y || target.Y+target.H > pane.Y+32 {
		t.Fatalf("target latency should be in the first row of the floating panel: target=%+v group=%+v pane=%+v", target, group, pane)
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
	session.route, session.latency = session.route[2:], session.latency[2:]
	tt.Frame()
	if _, ok := tt.Find("SSH · Compute · 231 ms"); !ok {
		t.Fatal("direct connection did not show the SSH latency")
	}
	if _, ok := tt.Find("SSH jump host latency"); ok {
		t.Fatal("direct connection showed a jump host")
	}
	tt.ClickAt(20, target.Y+target.H/2)
	if !clicked {
		t.Fatal("the area beside the floating badge intercepted a terminal click")
	}
}
