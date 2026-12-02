package store

import (
	"testing"

	"netdog/internal/domain"
)

func TestTerminalTelemetryVaultRoundTripPreservesEmptySelection(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var state State
	var none domain.TerminalMetric
	state.Settings.TerminalTelemetry = domain.TerminalTelemetry{Metrics: &none, Seconds: 15, Disabled: true}
	if err := s.Save(state); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.Load()
	if err != nil || !ok {
		t.Fatalf("load vault: found=%v err=%v", ok, err)
	}
	prefs := got.Settings.TerminalTelemetry
	if prefs.Selection() != 0 || !prefs.Disabled || prefs.RefreshSeconds() != 15 {
		t.Fatalf("unexpected saved telemetry settings: %+v", prefs)
	}
}
