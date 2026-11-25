package domain

import (
	"strings"
	"testing"
)

func TestRemoteDesktopHostDefaultsAndValidation(t *testing.T) {
	h := NormalizeHost(Host{Hostname: "[2001:db8::1]", Protocol: ProtocolVNC})
	if h.Address() != "[2001:db8::1]:5900" || h.ValidateRemoteDesktop() != nil {
		t.Fatalf("bad VNC defaults: %+v", h)
	}
	h = NormalizeHost(Host{Hostname: "rdp.example.test", Protocol: ProtocolRDP, Username: `OFFICE\alice`, RDPCertificate: strings.Repeat("A1:", 31) + "B2"})
	user, realm := h.RDPLogin()
	if h.Port != 3389 || user != "alice" || realm != "OFFICE" || h.RDPCertificate != strings.Repeat("a1", 31)+"b2" || h.ValidateRemoteDesktop() != nil {
		t.Fatalf("bad RDP defaults: %+v", h)
	}
	for _, invalid := range []Host{{Protocol: ProtocolRDP, Hostname: "rdp.example.test"},
		{Protocol: ProtocolVNC, Hostname: "host:5908"}, {Protocol: ProtocolVNC, Hostname: "host", Port: 70000},
		{Protocol: ProtocolRDP, Hostname: "host", Username: "alice", RDPCertificate: "not a fingerprint"}} {
		if invalid.ValidateRemoteDesktop() == nil {
			t.Errorf("accepted invalid host %+v", invalid)
		}
	}
}
