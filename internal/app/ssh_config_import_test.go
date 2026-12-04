package app

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/store"
	"netdog/internal/testutil/sshtest"
	sshtransport "netdog/internal/transport/ssh"
)

func TestSSHConfigImportView(t *testing.T) {
	for _, platform := range []string{"linux", "android", "ios"} {
		t.Run(platform, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config")
			if err := os.WriteFile(path, []byte(`
Host jump
 HostName jump.example
 User ops
 IdentityFile ~/.ssh/gateway
Host target
 HostName target.internal
 User dev
 ProxyJump jump
Host skip-this
 User dev
`), 0o600); err != nil {
				t.Fatal(err)
			}
			s, err := store.Open(filepath.Join(dir, "state"))
			if err != nil {
				t.Fatal(err)
			}
			a := New()
			t.Cleanup(a.CloseAll)
			if err := a.AttachStore(s); err != nil {
				t.Fatal(err)
			}
			width, height := 390, 780
			if platform == "linux" {
				opts := a.WindowOptions(platform)
				width, height = opts.MinWidth, opts.MinHeight
			} else {
				a.MobileWindowOptions(platform)
			}
			tt := ui.NewTester(a.View, width, height)
			if err := tt.Click("Hosts"); err != nil {
				t.Fatal(err)
			}
			if platform == "linux" {
				if button, ok := tt.Find("Import SSH config"); !ok || button.X <= sidebarWidth {
					t.Fatal("import button is missing from the desktop Hosts page")
				}
			}
			if err := tt.Click("Import SSH config"); err != nil {
				t.Fatal(err)
			}
			if a.sshConfigImport == nil {
				t.Fatal("import panel did not open")
			}
			_, defaultPath := tt.Find("Read ~/.ssh/config")
			if defaultPath != (platform == "linux") {
				t.Fatal("unexpected default path option")
			}
			awaitKeyImport(t, a.loadSSHConfig(a.sshConfigImport, func() ([]string, error) { return []string{path}, nil }))
			tt.Frame()
			if len(a.Hosts) != 0 || !tt.HasText("ops@jump.example → dev@target.internal") ||
				!tt.HasText("Identity file for jump: ~/.ssh/gateway") {
				t.Fatal("expected a preview without saved changes")
			}
			for _, label := range []string{"jump", "skip-this", "Import selected"} {
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			state, _, err := s.Load()
			if err != nil || len(state.Hosts) != 2 || state.Hosts[0].Label != "jump" ||
				state.Hosts[1].Label != "target" || state.Hosts[1].JumpHostID != state.Hosts[0].ID {
				t.Fatalf("import should add only the selected host and its jump: %+v, %v", state.Hosts, err)
			}
		})
	}
}

func TestSSHConfigImportConnectsThroughSavedJump(t *testing.T) {
	target := sshtest.Start(t, "device", nil)
	const internalAddress = "device.invalid"
	jump := sshtest.Start(t, "gateway", map[string]string{
		internalAddress + ":22": net.JoinHostPort(target.Host.Hostname, fmt.Sprint(target.Host.Port)),
	})
	dir := t.TempDir()
	source := filepath.Join(dir, "config")
	config := fmt.Sprintf(`Host target
  HostName %s
  User %s
  ProxyJump gateway
Host gateway
  HostName %s
  User %s
  Port %d
`, internalAddress, target.Host.Username, jump.Host.Hostname, jump.Host.Username, jump.Host.Port)
	if err := os.WriteFile(source, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	vault, err := store.Open(filepath.Join(dir, "vault"))
	if err != nil {
		t.Fatal(err)
	}
	app := New()
	t.Cleanup(app.CloseAll)
	if err := app.AttachStore(vault); err != nil {
		t.Fatal(err)
	}
	// Re-import must preserve any authentication configured for the gateway.
	app.Hosts = append(app.Hosts, jump.Host)
	dialog := &sshConfigImport{}
	app.sshConfigImport = dialog
	awaitKeyImport(t, app.loadSSHConfig(dialog, func() ([]string, error) { return []string{source}, nil }))
	app.confirmSSHConfig(dialog)
	state, _, err := vault.Load()
	if err != nil || len(state.Hosts) != 2 || state.Hosts[1].JumpHostID != jump.Host.ID {
		t.Fatalf("expected the imported target to use the saved gateway: %v", err)
	}
	app.Hosts = state.Hosts
	app.Hosts[1].Password = target.Host.Password
	route, err := app.sshRoute(app.Hosts[1])
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := sshtransport.DialClientRouteWithApproval(ctx, route, filepath.Join(dir, "known_hosts"), true, func(context.Context, sshtransport.HostKeyChallenge) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	select {
	case addr := <-jump.Forwarded:
		if addr != internalAddress+":22" {
			t.Fatalf("unexpected forwarded address %q", addr)
		}
	case <-ctx.Done():
		t.Fatal("the saved route did not use the gateway")
	}
}
