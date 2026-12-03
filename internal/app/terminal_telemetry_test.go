package app

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	sshTransport "netdog/internal/transport/ssh"
)

func TestTerminalTelemetryWrapsAndPassesInput(t *testing.T) {
	a := newTestApp()
	a.Settings.Language = domain.LanguageEnglish
	a.sessionConns["remote"] = &sshTransport.Conn{}
	for _, metric := range terminalTelemetryMetrics {
		a.Settings.TerminalTelemetry.SetMetric(metric.metric, true)
	}
	sample := monitorFixture()
	sample.DiskIO = append(sample.DiskIO, domain.SystemDiskIO{Name: "idle", ReadRate: metric(0)})
	sample.Network = append(sample.Network, domain.SystemNetwork{Name: "idle", Upload: metric(0), Download: metric(0)})
	a.monitorData["remote"] = monitorState{Telemetry: sample}
	clicked := false
	view := func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			terminalViewport(c, func() {
				if ui.ButtonBase(c).Fill().Label("Terminal output").Clicked() {
					clicked = true
				}
				a.terminalConnectionOverlay(c, "remote")
			})
		})
	}
	tt := ui.NewTester(view, 220, 320)
	pane, ok := tt.Find("Terminal output")
	if !ok {
		t.Fatal("missing terminal")
	}
	cpu, ok := tt.Find("CPU utilization · 28%")
	if !ok {
		t.Fatal("missing CPU overlay")
	}
	network, ok := tt.Find("Network download speed · eth0 · 1.2 MB/s")
	if !ok || network.Y <= cpu.Y || network.X+network.W > pane.X+pane.W-7 || network.H < 20 {
		t.Fatalf("network badge should wrap inside the pane: cpu=%+v network=%+v pane=%+v", cpu, network, pane)
	}
	for _, label := range []string{"Memory usage · 38%", "Memory read bandwidth · —", "Disk usage · / · 36%",
		"Disk read speed · nvme0n1 · 4.0 MB/s", "Network upload speed · eth0 · 44.6 KB/s"} {
		if _, ok := tt.Find(label); !ok {
			t.Errorf("missing badge %q", label)
		}
	}
	tt.ClickAt(cpu.X+cpu.W/2, cpu.Y+cpu.H/2)
	if !clicked {
		t.Error("the overlay intercepted a terminal click")
	}
	a.Settings.TerminalTelemetry.Disabled = true
	tt.Frame()
	if _, ok := tt.Find("CPU utilization · 28%"); ok {
		t.Error("disabled overlay still visible")
	}
	if after, _ := tt.Find("Terminal output"); pane != after {
		t.Fatalf("overlay changed terminal bounds: before=%+v after=%+v", pane, after)
	}
}

func TestSplitTerminalTelemetryFollowsFocusAtWorkspaceCorner(t *testing.T) {
	a := paneMotionFixture()
	a.Settings.Language = domain.LanguageEnglish
	a.splitTrees["a"].Direction = domain.SplitHorizontal
	for i, session := range a.Sessions {
		a.Sessions[i].Status = domain.SessionConnected
		extensionTerminal(t, a, session.ID)
		a.sessionConns[session.ID] = &sshTransport.Conn{}
		a.monitorData[session.ID] = monitorState{Telemetry: domain.SystemSnapshot{CPU: metric(20 + 30*float64(i))}}
		a.sshSessions[session.ID] = &sshSession{
			route: []domain.Host{{Label: session.Title}},
			latency: []sshTransport.LatencySample{
				{State: sshTransport.LatencyMeasured, RTT: time.Duration(30+30*i) * time.Millisecond},
			},
		}
	}
	_, colors := a.appearance(false)
	const width = 800
	tt := ui.NewTester(terminalWorkspaceTestView(a, colors), width, 600)
	checkBadges := func(cpu, latency, otherCPU, otherLatency string) {
		t.Helper()
		location, ok := tt.Find(latency)
		if !ok || location.X+location.W != width-8 || location.Y != 6 {
			t.Fatalf("latency for %q should be at the workspace corner: %+v", latency, location)
		}
		if badge, ok := tt.Find(cpu); !ok || badge.Y < location.Y+location.H || badge.Y >= 60 {
			t.Fatalf("CPU badge for %q should be just below the latency: %+v", cpu, badge)
		}
		for _, label := range []string{otherCPU, otherLatency} {
			if _, ok := tt.Find(label); ok {
				t.Fatalf("inactive pane still shows %q", label)
			}
		}
	}
	checkBadges("CPU utilization · 20%", "SSH · First · 30 ms", "CPU utilization · 50%", "SSH · Second · 60 ms")
	bottom := paneRect(t, tt, "Second")
	tt.ClickAt(bottom.X+40, bottom.Y+40)
	if a.Active != "b" {
		t.Fatal("clicking the lower terminal did not focus it")
	}
	checkBadges("CPU utilization · 50%", "SSH · Second · 60 ms", "CPU utilization · 20%", "SSH · First · 30 ms")
}

func TestTerminalTelemetrySettingsEditWhilePaused(t *testing.T) {
	a := newTestApp()
	a.Settings.Language = domain.LanguageEnglish
	tt := ui.NewTester(func(c *ui.Context) {
		a.terminalTelemetrySettingsPage(c, c.Theme().Background)
	}, 415, 790)
	for _, label := range []string{"Show metrics in SSH terminals", "Disk read speed", "Metric refresh interval", "15 s"} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
	}
	prefs := a.Settings.TerminalTelemetry
	if !prefs.Disabled || prefs.Selection()&domain.TerminalMetricDiskRead == 0 || prefs.RefreshSeconds() != 15 {
		t.Fatalf("settings were not edited: %+v", prefs)
	}
}

func TestTerminalTelemetryCancellationLeavesPanelAndKeepaliveIndependent(t *testing.T) {
	a := newTestApp()
	a.Active = "remote"
	a.Sessions = []domain.Session{{ID: "remote", Status: domain.SessionConnected}}
	conn := &sshTransport.Conn{}
	a.sessionConns["remote"] = conn
	session := &sshSession{}
	session.latencyDisplay.Store(&sshLatencyDisplay{changed: make(chan struct{})})
	a.sshSessions["remote"] = session
	options := a.monitorOptions("remote")
	if options.telemetry != 3*time.Second || options.panel || options.memoryBandwidth {
		t.Fatalf("unexpected default sampler: %+v", options)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	a.monitorRuns["remote"] = &monitorRun{id: "remote", conn: conn, options: options, cancel: stop}
	a.reconcileMonitor()
	if session.latencyDisplay.Load().interval != 3*time.Second || ctx.Err() != nil {
		t.Fatal("visible SSH terminal did not keep its sampling configuration")
	}
	a.Settings.TerminalTelemetry.Disabled = true
	a.reconcileMonitor()
	if ctx.Err() == nil || a.monitorRuns["remote"] != nil || session.latencyDisplay.Load().interval != 0 {
		t.Fatal("disabled overlays left a sampler or latency reporting active")
	}
	if a.sessionConns["remote"] != conn {
		t.Fatal("disabling telemetry removed the authenticated connection")
	}
	a.addToolPane("remote", toolMonitor)
	if options := a.monitorOptions("remote"); !options.panel || options.telemetry != 0 {
		t.Fatalf("disabling the overlay affected the full monitor: %+v", options)
	}
}
