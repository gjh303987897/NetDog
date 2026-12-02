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
			a.terminalViewport(c, "remote", func() {
				if ui.ButtonBase(c).Fill().Label("Terminal output").Clicked() {
					clicked = true
				}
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
