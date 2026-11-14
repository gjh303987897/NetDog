package domain

import "testing"

func TestNormalizeHostDefaults(t *testing.T) {
	host := NormalizeHost(Host{Hostname: " example.net ", Username: " ops "})
	if host.Protocol != ProtocolSSH || host.Port != 22 {
		t.Fatalf("protocol/port = %q/%d", host.Protocol, host.Port)
	}
	if host.Label != "example.net" || host.Username != "ops" {
		t.Fatalf("host = %+v", host)
	}
}

func TestHostMatchesLabelAddressAndGroup(t *testing.T) {
	host := NormalizeHost(Host{Label: "Edge Gateway", Hostname: "edge-01.example.net", Group: "Production"})
	for _, query := range []string{"", "gateway", "EDGE-01", "production"} {
		if !host.Matches(query) {
			t.Errorf("host does not match %q", query)
		}
	}
	if host.Matches("database") {
		t.Error("host matches an unrelated query")
	}
}

func TestHostAddress(t *testing.T) {
	host := NormalizeHost(Host{Hostname: "example.net", Username: "ops", Port: 2222})
	if got := host.Address(); got != "ops@example.net:2222" {
		t.Fatalf("address = %q", got)
	}
	local := NormalizeHost(Host{Protocol: ProtocolLocal})
	if got := local.Address(); got != "localhost" {
		t.Fatalf("local address = %q", got)
	}
}
