package terminaloutput

import (
	"math"
	"strings"
	"testing"
)

func visualReport(t *testing.T, command, output string) *CommandReport {
	t.Helper()
	lens := utilityLens(command, output)
	if lens == nil || lens.Report == nil {
		t.Fatalf("%s did not produce a report", command)
	}
	return lens.Report
}

func TestReportMemoryUsesAvailableAndKeepsSwapSeparate(t *testing.T) {
	rows := visualReport(t, "free -h", "total used free shared buff/cache available\n"+
		"Mem: 2Gi 100Mi 32Mi 1Mi 1Gi 512Mi\nSwap: 1Gi 128Mi 896Mi").Rows
	memory, ok := rows[0].Visual.(MemoryVisual)
	if !ok || memory.Fraction != 0.25 || memory.Available != "512Mi" || !memory.Rounded || !strings.Contains(rows[0].Text, "used 100Mi") {
		t.Fatalf("memory should use available and retain reported fields: %+v", rows[0])
	}
	swap, ok := rows[1].Visual.(MemoryVisual)
	if !ok || swap.Fraction != 0.125 || swap.Free != "896Mi" {
		t.Fatalf("incorrect swap display: %+v", rows[1])
	}
	if row := visualReport(t, "free -b", "total used free\nSwap: 0 0 0").Rows[0]; row.Visual != (MemoryVisual{Total: "0", Used: "0", Free: "0", Swap: true, Empty: true}) {
		t.Fatalf("zero swap should show a label without a bar: %+v", row)
	}
	if row := visualReport(t, "free", "total used free\nMem: 1024 512 256").Rows[0]; row.Visual != nil {
		t.Fatalf("missing available column produced a memory bar: %+v", row)
	}
}

func TestReportDUComparesSiblingsAndSeparatesSubtotals(t *testing.T) {
	rows := visualReport(t, "du -hc -d 2 .",
		"512M\t./文档/子目录\n1G\t./文档/大目录\n2G\t./文档\n32M\t./缓存\n2.1G\t.\n2.1G\ttotal").Rows
	want := []ReportVisual{
		UsageVisual{Compared: true, Fraction: 0.5},
		UsageVisual{Compared: true, Fraction: 1},
		UsageVisual{Subtotal: true}, nil, UsageVisual{Subtotal: true}, UsageVisual{Total: true},
	}
	for i, visual := range want {
		if got := rows[i].Visual; got != visual {
			t.Errorf("%s chart is %+v, want %+v", rows[i].Text, got, visual)
		}
	}
	rows = visualReport(t, "du -shc total other", "512K\ttotal\n1M\tother\n1.5M\ttotal").Rows
	if rows[0].Visual != (UsageVisual{Compared: true, Fraction: 0.5}) || rows[2].Visual != (UsageVisual{Total: true}) {
		t.Fatalf("a path named total was confused with the footer: %+v", rows)
	}
}

func TestReportPingSummarySurvivesTruncationAndRetainsBSDValues(t *testing.T) {
	report := visualReport(t, "ping -c 200 localhost", strings.Repeat("64 bytes from localhost: time=1 ms\n", 200)+
		"200 packets transmitted, 200 received, 0% packet loss, time 200ms\nrtt min/avg/max/mdev = 1/1/1/0 ms")
	summary, ok := report.Summary.Visual.(*PingVisual)
	if !ok || summary.Sent != 200 || summary.Loss != 0 || summary.RTT != "rtt min/avg/max/mdev = 1/1/1/0 ms" ||
		summary.Details != "time 200ms" || report.Total != 200 || len(report.Rows) != maxUtilityRows {
		t.Fatalf("incorrect summary after truncation: %+v", summary)
	}
	for _, fixture := range []struct {
		output string
		loss   float64
	}{
		{"3 packets transmitted, 2 packets received, +1 duplicates, 33,3% packet loss", 0.333},
		{"3 packets transmitted, 0 packets received, 100.0% packet loss", 1},
	} {
		v := visualReport(t, "ping6 -c 3 localhost", fixture.output).Summary.Visual.(*PingVisual)
		if math.Abs(v.Loss-fixture.loss) > 1e-9 {
			t.Errorf("%q rendered as %v loss", fixture.output, v.Loss)
		}
	}
	if report := visualReport(t, "ping -c 1 localhost", "0 packets transmitted, 0 received, 0% packet loss"); report.Summary != nil {
		t.Fatal("zero transmissions produced a chart")
	}
}

func TestReportGitDiffUsesSharedLineCountScale(t *testing.T) {
	rows := visualReport(t, "git diff --cached --numstat", "15\t5\t目录/large file\n2\t1\tsmall\n-\t-\timage.png").Rows
	want := []DiffVisual{{Added: 15, Removed: 5, Scale: 20}, {Added: 2, Removed: 1, Scale: 20}, {Binary: true}}
	for i, visual := range want {
		if rows[i].Visual != visual {
			t.Errorf("row %d = %+v, want %+v", i, rows[i], visual)
		}
	}
}

func TestReportSystemctlSeparatesRuntimeAndFileState(t *testing.T) {
	rows := visualReport(t, "systemctl status nginx --no-pager", "○ nginx.service - Web server\n"+
		"     Loaded: loaded (/etc/systemd/system/nginx.service; enabled; preset: disabled)\n"+
		"     Active: active (exited) since Mon 2026-11-30\n"+
		"Nov 30 server nginx[10]: request failed with code 500").Rows
	if rows[1].Visual.(ServiceVisual).FileState != "enabled" ||
		rows[2].Visual != (ServiceVisual{Active: "active", Sub: "exited", Details: "since Mon 2026-11-30"}) ||
		rows[3].Visual != nil || rows[3].Tone != ReportNormal {
		t.Fatalf("runtime, enablement and logs were mixed: %+v", rows)
	}
	rows = visualReport(t, "systemctl --failed --no-pager", "UNIT LOAD ACTIVE SUB DESCRIPTION\n"+
		"● nginx.service loaded failed failed Web server\n\n1 loaded units listed.").Rows
	if v := rows[1].Visual.(ServiceVisual); v.Unit != "nginx.service" || v.Active != "failed" || v.Description != "Web server" {
		t.Fatalf("failed unit was not parsed: %+v", v)
	}
	rows = visualReport(t, "systemctl list-unit-files --no-legend", "nginx.service disabled enabled").Rows
	if v := rows[0].Visual.(ServiceVisual); v.FileState != "disabled" || v.Preset != "enabled" || v.Active != "" {
		t.Fatalf("unit file shows invented runtime state: %+v", v)
	}
	if report := visualReport(t, "systemctl --failed --no-pager --no-legend", ""); len(report.Rows) != 0 {
		t.Fatalf("empty unit list has rows: %+v", report)
	}
}
