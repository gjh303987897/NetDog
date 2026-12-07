package domain

import "testing"

func TestVaultDisplayAndMatches(t *testing.T) {
	key := SSHKey{Label: "Deploy", PublicKey: "ssh-ed25519 AAAA"}
	if key.DisplayName() != "Deploy" || !key.Matches("ed25519") || key.Matches("missing") {
		t.Fatalf("key = %+v", key)
	}
	port := PortForward{LocalPort: 8080, RemoteHost: "db.internal", RemotePort: 5432}
	if port.Address() != "127.0.0.1:8080 -> db.internal:5432" || !port.Matches("8080") {
		t.Fatalf("port = %+v", port)
	}
	known := KnownHost{Hostname: "example.net", Port: 22}
	if known.Address() != "example.net:22" {
		t.Fatalf("address = %q", known.Address())
	}
}

func TestPortForwardIPv6Destination(t *testing.T) {
	for _, host := range []string{"::1", "[::1]", " ::1 "} {
		port := PortForward{LocalPort: 8080, RemoteHost: host, RemotePort: 3430}
		if got := port.DestinationAddress(); got != "[::1]:3430" {
			t.Fatalf("destination for %q = %q", host, got)
		}
	}
}
