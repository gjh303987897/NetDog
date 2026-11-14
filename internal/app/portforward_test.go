package app

import (
	"testing"

	"netcatty/internal/domain"
)

func TestValidateForward(t *testing.T) {
	valid := domain.PortForward{LocalPort: 8080, RemoteHost: "127.0.0.1", RemotePort: 80}
	if err := validateForward(valid); err != nil {
		t.Fatalf("valid forward: %v", err)
	}
	for _, tc := range []domain.PortForward{
		{LocalPort: 0, RemoteHost: "127.0.0.1", RemotePort: 80},
		{LocalPort: 70000, RemoteHost: "127.0.0.1", RemotePort: 80},
		{LocalPort: 8080, RemoteHost: "", RemotePort: 80},
		{LocalPort: 8080, RemoteHost: "127.0.0.1", RemotePort: 0},
	} {
		if err := validateForward(tc); err == nil {
			t.Fatalf("forward %+v was accepted", tc)
		}
	}
}

func TestStartPortForwardNeedsSSHHost(t *testing.T) {
	app := New()
	app.Ports = append(app.Ports, domain.PortForward{ID: "missing", Label: "Missing", HostID: "nope", LocalPort: 18080, RemoteHost: "127.0.0.1", RemotePort: 80})
	app.StartPortForward("missing")
	if !app.PortFailed("missing") {
		t.Fatal("missing host did not fail")
	}
}
