package app

import (
	"context"
	"fmt"
	"image/png"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/monitor"
	"netdog/internal/testutil/sshtest"
	sshTransport "netdog/internal/transport/ssh"
)

func metric(n float64) *float64 { return &n }

func monitorFixture() domain.SystemSnapshot {
	return domain.SystemSnapshot{
		Platform: "linux", Hostname: "production.internal", At: time.Date(2026, 11, 16, 10, 20, 30, 0, time.UTC),
		CPU: metric(28.5), Memory: domain.SystemMemory{Total: 16 << 30, Available: 10 << 30},
		GPUs:    []domain.SystemGPU{{Name: "NVIDIA RTX 4090", Utilization: metric(42), MemoryUsed: 4 << 30, MemoryTotal: 24 << 30, Temperature: metric(58)}},
		Disks:   []domain.SystemDisk{{Name: "/dev/nvme0n1p1", Mount: "/", Total: 500 << 30, Used: 180 << 30}},
		Network: []domain.SystemNetwork{{Name: "eth0", Received: 4 << 30, Sent: 1 << 30, Download: metric(1234567), Upload: metric(45678)}},
		DiskIO:  []domain.SystemDiskIO{{Name: "nvme0n1", ReadRate: metric(4212345), WriteRate: metric(1356789)}},
	}
}

func seedMonitorPane(a *App, id string, cancel context.CancelFunc) *monitorRun {
	a.addToolPane(id, toolMonitor)
	run := &monitorRun{id: id, cancel: cancel, options: monitorOptions{panel: true}}
	a.monitorRuns[id] = run
	a.monitorData[id] = monitorState{Snapshot: monitorFixture()}
	return run
}

func TestMonitorLeftLayoutToggleAndNavigation(t *testing.T) {
	a := New()
	a.Sessions = []domain.Session{{ID: "one", Title: "Production", Status: domain.SessionConnected}}
	a.Active = "one"
	term := extensionTerminal(t, a, "one")
	term.Feed([]byte("ops@production:~$ "))
	seedMonitorPane(a, "one", func() {})
	t.Cleanup(a.CloseAll)
	tt := ui.NewTester(a.View, 1320, 820)
	tt.Frame()
	for _, text := range []string{"System monitor", "CPU", "GPU", "Memory", "Storage", "Network"} {
		if !tt.HasText(text) {
			t.Fatalf("missing metric %q", text)
		}
	}
	monitorRect, ok := tt.Find("System metrics")
	if !ok {
		t.Fatal("metrics scroll view missing")
	}
	terminalRect, ok := tt.Find("Terminal")
	if !ok || terminalRect.X <= monitorRect.X {
		t.Fatal("monitor is not left of the terminal")
	}
	if pane := paneRect(t, tt, "Production"); terminalRect.Y-pane.Y > 1 {
		t.Fatal("terminal content should start at the top of its pane")
	}
	if divider, ok := tt.Find("Divider"); ok {
		x, y := divider.X+divider.W/2, divider.Y+divider.H/2
		tt.Press(x, y)
		tt.Move(x-80, y)
		tt.Release(x-80, y)
		if a.splitTrees["one"].Percent >= 49 {
			t.Fatalf("monitor divider did not resize: %v", a.splitTrees["one"].Percent)
		}
	} else {
		t.Fatal("monitor divider is missing")
	}
	tt.Scroll(monitorRect.X+20, monitorRect.Y+100, 0, 10000)
	if !tt.HasText("Disk I/O") {
		t.Fatal("lower metric cards missing")
	}
	if err := tt.Click("Close monitor"); err != nil {
		t.Fatal(err)
	}
	if a.MonitorOpen() || len(a.monitorRuns) != 0 || a.terminals["one"] != term {
		t.Fatal("closing monitor affected terminal or kept worker")
	}
	if _, ok := tt.Find("System resources"); ok {
		t.Fatal("a toolbar button still takes up space in the terminal")
	}
	a.Section = SectionSettings
	tt.Frame()
	chooseTabMenuItem(t, tt, "Production", "Open system resources")
	if !a.MonitorOpen() || !tt.HasText("System monitor") {
		t.Fatal("tab menu did not open system resources from settings")
	}
	tt.Advance(time.Second)
	tt.Frame()
	binding := a.shortcuts()[domain.ShortcutMonitor]
	pressShortcut(tt, binding)
	if a.MonitorOpen() || tt.HasText("System monitor") {
		t.Fatal("the shortcut did not close the monitor opened from the tab menu")
	}
	pressShortcut(tt, binding)
	chooseTabMenuItem(t, tt, "Production", "Close system resources")
	if a.MonitorOpen() || tt.HasText("System monitor") {
		t.Fatal("the tab menu did not close the monitor opened by the shortcut")
	}
	a.Section = SectionSettings
	a.addToolPane("one", toolMonitor)
	tt.Frame()
	if tt.HasText("System monitor") || len(a.monitorRuns) != 0 {
		t.Fatal("monitor overlaps settings or keeps sampling hidden panel")
	}
}

func TestMonitorTabMenuKeepsEachSplitTarget(t *testing.T) {
	a := New()
	t.Cleanup(a.CloseAll)
	a.Sessions = []domain.Session{
		{ID: "one", Title: "First", Status: domain.SessionConnecting},
		{ID: "two", Title: "Second", RootID: "one", Status: domain.SessionConnecting},
		{ID: "other", Title: "Another tab", Status: domain.SessionConnecting},
	}
	a.splitTrees["one"] = &domain.Pane{SessionID: "one"}
	root := a.splitTrees["one"]
	domain.SplitPaneToward(&root, "one", "two", domain.PaneDown)
	a.Active = "other"
	tt := ui.NewTester(a.View, 1320, 820)
	chooseTabMenuItem(t, tt, "First", "Open system resources")
	if !a.MonitorOpen() || a.Active != "one" {
		t.Fatal("monitor did not open for selected terminal")
	}
	first := a.toolPaneID("one", toolMonitor)
	a.SelectSession("two")
	tt.Frame()
	chooseTabMenuItem(t, tt, "First", "Open system resources")
	second := a.toolPaneID("two", toolMonitor)
	if second == "" || second == first || a.toolPaneID("one", toolMonitor) != first {
		t.Fatal("another terminal did not open a separate monitor")
	}
	chooseTabMenuItem(t, tt, "First", "Close system resources")
	if a.MonitorOpen() || a.Active != "two" || a.toolPaneID("one", toolMonitor) != first {
		t.Fatal("closing this terminal's monitor affected another target")
	}
}

func TestMonitorLocalLifecycleAndUnsupportedTransports(t *testing.T) {
	a := New()
	t.Cleanup(a.CloseAll)
	a.Sessions = []domain.Session{
		{ID: "local", Title: "Local", Local: true, Status: domain.SessionConnected},
		{ID: "telnet", Title: "Device", Status: domain.SessionConnected},
	}
	a.Active = "local"
	a.ToggleMonitor()
	waitTerminalExtension(t, a, func() bool { return !a.monitorData["local"].Snapshot.At.IsZero() || a.monitorData["local"].Error != "" })
	a.stateMu.Lock()
	state := a.monitorData["local"]
	a.stateMu.Unlock()
	if state.Error != "" || state.Snapshot.Hostname == "" || state.Snapshot.Memory.Total == 0 {
		t.Fatalf("local sampling failed: %+v", state)
	}
	a.SelectSession("telnet")
	if len(a.monitorRuns) != 0 || a.MonitorOpen() {
		t.Fatal("switching workspaces left the local monitor active")
	}
	a.ToggleMonitor()
	if len(a.monitorRuns) != 0 || a.monitorData["telnet"].Notice != "Monitoring requires a local or SSH session." {
		t.Fatal("non-SSH session fell back to local monitoring")
	}
	a.SelectSession("local")
	if a.monitorRuns["local"] == nil {
		t.Fatal("returning to local session did not restart sampling")
	}
	a.ToggleMonitor()
	if len(a.monitorRuns) != 0 {
		t.Fatal("hide did not cancel monitoring")
	}
}

func TestMonitorSSHThroughJumpTargetsFinalMachine(t *testing.T) {
	var commands atomic.Int32
	final := sshtest.StartWithExec(t, "target", nil, func(_ context.Context, command string) (string, uint32) {
		commands.Add(1)
		if command == "uname -s" {
			return "Linux\n", 0
		}
		if strings.Contains(command, "ss -H") {
			return `tcp LISTEN 0 128 127.0.0.1:8080 0.0.0.0:* users:(("web",pid=43,fd=5))`, 0
		}
		if strings.Contains(command, "ps -A") {
			return "43 120 ops web\n", 0
		}
		if strings.Contains(command, "docker container ls --all") {
			return `{"ID":"c1","Names":"frontend","Image":"nginx","Status":"Up 2 days"}`, 0
		}
		if strings.Contains(command, "docker image ls") {
			return `{"ID":"i1","Repository":"nginx","Tag":"stable","Size":"50MB"}`, 0
		}
		if strings.Contains(command, "'config' 'view'") {
			return "private-context\nproduction\n", 0
		}
		if strings.Contains(command, "'get' 'pods'") {
			if strings.Contains(command, `{{template "status"`) {
				return "\"item\"\t\"0\"\t\n\"pod\"\t\"production\"\t\"backend-123\"\t\"uid\"\t\"node-1\"\t\"Running\"\t\"\"\t\"\"\t\"\"\t\n\"container\"\t\"api\"\t\"250m\"\t\"32Mi\"\t\"1\"\t\"64Mi\"\t\n\"status\"\t\"api\"\t\"false\"\t\"4\"\t\"CrashLoopBackOff\"\t\"\"\t\"\"\t\"OOMKilled\"\t\"137\"\t\n", 0
			}
			return "\"item\"\t\"0\"\t\n\"pod\"\t\"production\"\t\"backend-123\"\t\"uid\"\t\"node-1\"\t\"Running\"\t\"\"\t\"\"\t\"\"\t\n", 0
		}
		if strings.Contains(command, "'get' '--raw'") {
			return `{"items":[{"metadata":{"name":"backend-123","namespace":"production"},"timestamp":"2026-12-04T10:00:15Z","containers":[{"name":"api","usage":{"cpu":"120m","memory":"32Mi"}}]}]}`, 0
		}
		if strings.Contains(command, "exec k3s kubectl") {
			return "", 0
		}
		if strings.Contains(command, "__NETDOG_CPU__") {
			return "__NETDOG_HOST__\nprivate-target\n__NETDOG_CPU__\ncpu 100 0 0 900 0 0 0 0\n__NETDOG_MEM__\nMemTotal: 16384 kB\nMemAvailable: 8192 kB\n__NETDOG_END__\n", 0
		}
		return "unexpected command", 1
	})
	jump := sshtest.StartWithExec(t, "jump", map[string]string{
		"target.internal:22": net.JoinHostPort(final.Host.Hostname, fmt.Sprint(final.Host.Port)),
	}, func(context.Context, string) (string, uint32) {
		t.Error("monitor command executed on jump host")
		return "", 1
	})
	host := final.Host
	host.Hostname, host.Port, host.JumpHostID = "target.internal", 22, jump.Host.ID
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := sshTransport.DialRouteWithApproval(ctx, []domain.Host{jump.Host, host}, filepath.Join(t.TempDir(), "known_hosts"), true, func(context.Context, sshTransport.HostKeyChallenge) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	a := New()
	t.Cleanup(a.CloseAll)
	a.Sessions = []domain.Session{{ID: "remote", Title: "Private target", Status: domain.SessionConnected}}
	a.Active = "remote"
	a.sessionConns["remote"] = conn
	extensionTerminal(t, a, "remote")
	a.ToggleMonitor()
	waitTerminalExtension(t, a, func() bool { return !a.monitorData["remote"].Telemetry.At.IsZero() })
	a.stateMu.Lock()
	initial := a.monitorData["remote"]
	a.stateMu.Unlock()
	if s := initial.Telemetry; s.Hostname != "private-target" || s.Platform != "linux" ||
		s.At != initial.Snapshot.At || commands.Load() != 2 {
		t.Fatalf("overlay and panel did not share the final target sample: %+v (commands=%d)", s, commands.Load())
	}
	for _, kind := range []monitor.Inspection{monitor.Processes, monitor.Listeners} {
		a.stateMu.Lock()
		a.monitorInventory("remote", kind)
		a.stateMu.Unlock()
		waitTerminalExtension(t, a, func() bool { return !a.monitorData["remote"].InventoryBusy })
		a.stateMu.Lock()
		state := a.monitorData["remote"]
		a.stateMu.Unlock()
		if state.InventoryError != "" || len(state.Inventory.Processes)+len(state.Inventory.Listeners) != 1 {
			t.Fatalf("%s inventory = %+v, %s", kind, state.Inventory, state.InventoryError)
		}
	}
	tt := ui.NewTester(a.View, 1320, 820)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	waitForInventory := func(kind monitor.Inspection, text string) {
		t.Helper()
		waitTerminalExtension(t, a, func() bool {
			state := a.monitorData["remote"]
			return state.InventoryKind == kind && !state.InventoryBusy
		})
		tt.Frame()
		if !tt.HasText(text) {
			t.Fatalf("%s view did not show %q", kind, text)
		}
	}
	click("System monitor view")
	click("Docker")
	waitForInventory(monitor.DockerContainers, "frontend")
	click("Docker resource")
	click("Images")
	waitForInventory(monitor.DockerImages, "nginx:stable")
	click("System monitor view")
	click("Kubernetes")
	waitForInventory(monitor.KubernetesOverview, "Pods not ready")
	click("Pods not ready")
	waitForInventory(monitor.KubernetesPods, "backend-123")
	if !tt.HasText("Kubernetes context: private-context") {
		t.Fatal("missing Kubernetes context")
	}
	if !tt.HasText("CrashLoopBackOff") || !tt.HasText("Restarts: 4") {
		t.Fatal("missing Pod status and restart count")
	}
	click("Container details and events")
	if !tt.HasText("Previous exit: OOMKilled · Code 137") {
		t.Fatal("container details were not expanded")
	}
	click("Hide details")
	click("Filter entries")
	tt.Type("not-present")
	if tt.HasText("backend-123") || !tt.HasText("No matching entries.") {
		t.Fatal("filter did not update the inventory")
	}
	a.ToggleMonitor()
	if _, err := conn.Write([]byte("terminal still alive")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, len("terminal still alive"))
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "terminal still alive" {
		t.Fatalf("monitor cancellation closed PTY: %q %v", buf, err)
	}
}

func TestKubernetesOverviewFitsNarrowPanel(t *testing.T) {
	a := New()
	state := monitorState{InventoryKind: monitor.KubernetesOverview, Inventory: monitor.Inventory{
		Context: "local-k3s", At: time.Now(),
		Kubernetes: &monitor.KubernetesInventory{
			Nodes: monitor.KubernetesSection[monitor.KubeNode]{Items: []monitor.KubeNode{{
				Name: "node", Conditions: []monitor.KubeCondition{{Type: "Ready", Status: "True"}},
			}}},
			Pods: monitor.KubernetesSection[monitor.KubePod]{Items: []monitor.KubePod{
				{Name: "backend", Phase: "Pending"},
				{Name: "completed", Phase: "Succeeded"},
			}},
		},
	}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(12).Gap(8).Children(func() { a.kubernetesView(c, "narrow", state) })
	}, 318, 680)
	tt.Frame()
	for _, label := range []string{"Nodes ready", "Nodes under pressure", "Pods not ready", "Workloads short of replicas", "Warning events"} {
		rect, ok := tt.Find(label)
		if !ok || rect.X < 0 || rect.X+rect.W > 318 || rect.Y+rect.H > 680 {
			t.Fatalf("overview does not fit: %s %+v", label, rect)
		}
	}
	if !tt.HasText("1 / 2") {
		t.Fatal("overview did not show the count of unready Pods")
	}
}

func TestKubernetesWorkloadGroupsShowEmptyState(t *testing.T) {
	a := New()
	a.Settings.Language = domain.LanguageChinese
	a.ApplyLanguage()
	const id = "workloads"
	a.monitorData[id] = monitorState{
		InventoryKind: monitor.KubernetesDeployments, KubeIssuesOnly: true,
		Inventory: monitor.Inventory{Context: "test", At: time.Now(), Kubernetes: &monitor.KubernetesInventory{
			Workloads: []monitor.KubeWorkloadGroup{
				{Kind: "Deployment", KubernetesSection: monitor.KubernetesSection[monitor.KubeWorkload]{Items: []monitor.KubeWorkload{
					{Name: "healthy-api", Ready: 2, Desired: 2},
				}}},
				{Kind: "StatefulSet"},
				{Kind: "DaemonSet", KubernetesSection: monitor.KubernetesSection[monitor.KubeWorkload]{Items: []monitor.KubeWorkload{
					{Name: "network-agent", Ready: 1, Desired: 3},
				}}},
				{Kind: "HPA", KubernetesSection: monitor.KubernetesSection[monitor.KubeWorkload]{Error: "workload data unavailable"}},
			},
		}},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.kubernetesView(c, id, a.monitorData[id]) })
	}, 380, 720)

	emptyGroups := func() []string {
		texts := tt.Texts()
		var groups []string
		for i, text := range texts {
			if i > 0 && text == "暂无信息" {
				groups = append(groups, texts[i-1])
			}
		}
		return groups
	}
	if groups := emptyGroups(); !slices.Equal(groups, []string{"Deployment", "StatefulSet"}) ||
		!tt.HasText("network-agent") || tt.HasText("healthy-api") || !tt.HasText("workload data unavailable") {
		t.Fatalf("unexpected workload view with issues filter: empty groups %v, texts %v", groups, tt.Texts())
	}
	if err := tt.Click(a.T("Show issues only")); err != nil {
		t.Fatal(err)
	}
	if groups := emptyGroups(); !slices.Equal(groups, []string{"StatefulSet"}) || !tt.HasText("healthy-api") {
		t.Fatalf("unexpected workload view after clearing the filter: empty groups %v, texts %v", groups, tt.Texts())
	}
}

func TestWriteSystemMonitorSnapshots(t *testing.T) {
	for _, tc := range []struct {
		name, language string
		width, height  int
	}{
		{"monitor-zh-narrow.png", domain.LanguageChinese, 1000, 680},
		{"monitor-light.png", domain.LanguageEnglish, 1320, 820},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := New()
			a.Settings.Language = tc.language
			a.ApplyLanguage()
			a.Sessions = []domain.Session{{ID: "demo", Title: "Production", Status: domain.SessionConnected}}
			a.Active = "demo"
			seedMonitorPane(a, "demo", func() {})
			extensionTerminal(t, a, "demo").Feed([]byte("ops@production:~$ "))
			t.Cleanup(a.CloseAll)
			tt := ui.NewTester(a.View, tc.width, tc.height)
			tt.Frame()
			tt.Frame()
			file, err := os.Create(filepath.Join("testdata", tc.name))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if err := png.Encode(file, tt.Image()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestKubernetesTrendKeepsRecentSamplesAndGaps(t *testing.T) {
	trend := kubeTrend{target: kubeTrendTarget{kind: monitor.KubernetesNodes, name: "node", context: "cluster"}}
	start := time.Unix(100, 0)
	sample := func(i int) *monitor.KubeSample {
		return &monitor.KubeSample{At: start.Add(time.Duration(i) * time.Minute), Usage: monitor.KubeResource{CPU: 1, Memory: 1024}}
	}
	for i := range kubeTrendLimit + 3 {
		trend.record(sample(i))
		trend.record(sample(i))
	}
	if len(trend.points) != kubeTrendLimit || trend.points[0].at != sample(3).At.Unix() {
		t.Fatalf("history did not retain precisely the newest unique samples: %d points", len(trend.points))
	}
	trend.collect(monitor.KubernetesPods, monitor.Inventory{})
	if trend.points[len(trend.points)-1].gap {
		t.Fatal("refreshing a different resource type interrupted the trend")
	}
	trend.collect(monitor.KubernetesNodes, monitor.Inventory{})
	trend.record(sample(kubeTrendLimit + 3))
	if !trend.points[len(trend.points)-2].gap || trend.points[len(trend.points)-1].gap {
		t.Fatal("a missing sample did not separate the surrounding observations")
	}
	trend.collect(monitor.KubernetesNodes, monitor.Inventory{Context: "other", Kubernetes: &monitor.KubernetesInventory{}})
	if len(trend.points) != 0 {
		t.Fatal("changing clusters kept the old trend")
	}
}
