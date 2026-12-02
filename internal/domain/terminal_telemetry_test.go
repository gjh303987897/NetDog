package domain

import "testing"

func TestTerminalTelemetrySelectionAndRefresh(t *testing.T) {
	var prefs TerminalTelemetry
	if prefs.Selection() != TerminalMetricLatency|TerminalMetricCPU|TerminalMetricMemory || prefs.RefreshSeconds() != 3 {
		t.Fatal("unexpected legacy defaults")
	}
	previous := prefs
	prefs.SetMetric(TerminalMetricDownload, true)
	prefs.SetMetric(TerminalMetricCPU, false)
	prefs.Disabled = true
	if prefs.Shows(TerminalMetricDownload) || prefs.Selection()&TerminalMetricDownload == 0 ||
		previous.Selection()&TerminalMetricDownload != 0 || prefs.Selection()&TerminalMetricCPU != 0 {
		t.Fatal("editing or disabling a metric changed unrelated preferences")
	}
	invalid := TerminalMetric(0xffff)
	prefs = (TerminalTelemetry{Metrics: &invalid, Seconds: -100}).Normalized()
	if *prefs.Metrics != terminalMetricMask || prefs.RefreshSeconds() != 3 || prefs.Seconds != 0 {
		t.Fatal("invalid saved settings were not normalized")
	}
}
