package app

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/store"
	"netdog/internal/testutil/keytest"
	"netdog/internal/testutil/sshtest"
	sshTransport "netdog/internal/transport/ssh"
)

func TestJumpHostEditorSelectionAndPersistence(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := New()
	if err := app.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	jump := domain.NormalizeHost(domain.Host{ID: "jump", Label: "Gateway", Hostname: "gateway.example.net", Username: "jump-user"})
	app.Hosts = []domain.Host{jump, {ID: "local", Label: "Local", Protocol: domain.ProtocolLocal}}
	app.BeginNewHost()
	app.hostDraft.Hostname = "10.0.0.20"
	app.hostDraft.Username = "device-user"
	tt := ui.NewTester(app.View, 1000, 900)
	if err := tt.Click("Direct connection"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Gateway · jump-user@gateway.example.net"); err != nil {
		t.Fatal(err)
	}
	if app.hostDraft.JumpHostID != "jump" {
		t.Fatal("selection did not store the jump host's stable ID")
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	state, _, err := s.Load()
	if err != nil || len(state.Hosts) != 3 || state.Hosts[2].JumpHostID != "jump" {
		t.Fatalf("jump selection not persisted: %v", err)
	}
	app.EditHost(state.Hosts[2].ID)
	tt.Frame()
	if !tt.HasText("Gateway · jump-user@gateway.example.net") {
		t.Fatal("editing did not restore the saved jump host")
	}
	if err := tt.Click("Gateway · jump-user@gateway.example.net"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Direct connection"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	state, _, err = s.Load()
	if err != nil || state.Hosts[2].JumpHostID != "" {
		t.Fatal("could not switch back to direct connection")
	}
}

func TestJumpHostEditorRejectsInvalidRoutesAndDeletion(t *testing.T) {
	app := New()
	app.Hosts = []domain.Host{
		domain.NormalizeHost(domain.Host{ID: "jump", Hostname: "gateway"}),
		domain.NormalizeHost(domain.Host{ID: "target", Hostname: "device", JumpHostID: "jump"}),
	}
	app.EditHost("jump")
	app.hostDraft.JumpHostID = "target"
	if err := app.SaveHostEditor(); !errors.Is(err, domain.ErrJumpHostCycle) || app.Hosts[0].JumpHostID != "" {
		t.Fatal("cycle was not rejected before mutating saved hosts")
	}
	app.hostDraft.JumpHostID = ""
	app.hostDraft.Protocol = domain.ProtocolTelnet
	if err := app.SaveHostEditor(); !errors.Is(err, domain.ErrJumpHostProtocol) {
		t.Fatal("protocol change broke a dependent target")
	}
	app.CancelHostEditor()
	app.DeleteHost("jump")
	if len(app.Hosts) != 2 || app.notice.Empty() {
		t.Fatal("referenced jump host was deleted without an explanation")
	}
	app.DeleteHost("target")
	app.DeleteHost("jump")
	if len(app.Hosts) != 0 {
		t.Fatal("unreferenced jump host could not be deleted")
	}
}

func TestBrokenJumpHostFailsAllConnectionEntries(t *testing.T) {
	app := New()
	host := domain.NormalizeHost(domain.Host{ID: "target", Hostname: "device", JumpHostID: "missing"})
	app.Hosts = []domain.Host{host}
	app.EditHost(host.ID)
	app.TestHostDraft()
	if app.hostTesting || !app.hostTestFailed || !strings.Contains(app.hostTestStatus.Source, "no longer exists") {
		t.Fatal("connection test ignored a missing jump host")
	}
	app.OpenHost(host)
	if len(app.Sessions) != 1 || !strings.Contains(app.Sessions[0].Error, "no longer exists") {
		t.Fatal("terminal ignored a missing jump host")
	}
	app.OpenSFTP(host.ID)
	if !app.sftpOpen || !strings.Contains(app.sftpError, "no longer exists") {
		t.Fatal("SFTP ignored a missing jump host")
	}
	app.Ports = []domain.PortForward{{ID: "forward", HostID: host.ID, LocalPort: 18080, RemoteHost: "db.internal", RemotePort: 5432}}
	app.StartPortForward("forward")
	if !app.PortFailed("forward") || !strings.Contains(app.PortStatus("forward"), "no longer exists") {
		t.Fatal("port forwarding ignored a missing jump host")
	}
}

func TestJumpRouteResolvesEachKeychainIdentity(t *testing.T) {
	app := New()
	jumpKey, targetKey := keytest.New(t), keytest.New(t)
	app.Keys = []domain.SSHKey{
		{ID: "jump-key", PrivateKey: jumpKey.Encrypted, Passphrase: jumpKey.Passphrase},
		{ID: "device-key", PrivateKey: targetKey.Private},
	}
	app.Hosts = []domain.Host{{ID: "jump", Hostname: "gateway", IdentityFileID: "jump-key"}}
	route, err := app.sshRoute(domain.Host{ID: "target", Hostname: "device", JumpHostID: "jump", IdentityFileID: "device-key"})
	if err != nil {
		t.Fatal(err)
	}
	for i, public := range []string{jumpKey.Public, targetKey.Public} {
		hop := route[i]
		if hop.PrivateKey != "" || hop.Passphrase != "" || hop.SSHSigner == nil {
			t.Fatalf("hop %d leaked key text or has no resolver", i)
		}
		signer, err := hop.SSHSigner(t.Context(), false)
		if err != nil || domain.SSHPublicKey(signer) != public {
			t.Fatalf("hop %d did not resolve its identity: %v", i, err)
		}
	}
}

func TestChineseJumpHostEditorAndMissingReference(t *testing.T) {
	app := New()
	app.Settings.Language = domain.LanguageChinese
	app.BeginNewHost()
	app.hostDraft.Hostname = "device"
	app.hostDraft.JumpHostID = "missing"
	tt := ui.NewTester(app.View, 1000, 900)
	if !tt.HasText("跳板机") || !tt.HasText("跳板机不可用 [missing]") {
		t.Fatal("missing jump host selection was lost or not translated")
	}
	if app.hostDraft.JumpHostID != "missing" {
		t.Fatal("rendering silently changed a broken route to a direct connection")
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("所选跳板机已不存在。") {
		t.Fatal("route validation was not translated")
	}
}

func TestPortForwardThroughJumpHost(t *testing.T) {
	// The target SSH server can reach a private TCP service; the outer jump
	// can reach only the target SSH endpoint.
	service, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	const greeting = "hello\n"
	go func() {
		conn, err := service.Accept()
		if err == nil {
			defer conn.Close()
			_, _ = io.WriteString(conn, greeting)
			_, _ = io.Copy(conn, conn)
		}
	}()
	target := sshtest.Start(t, "target", map[string]string{"service.internal:1234": service.Addr().String()})
	target.KeepAliveDelay.Store(int64(20 * time.Millisecond))
	jump := sshtest.Start(t, "jump", map[string]string{"device.internal:22": net.JoinHostPort(target.Host.Hostname, fmt.Sprint(target.Host.Port))})
	host := target.Host
	host.Hostname, host.Port, host.JumpHostID = "device.internal", 22, jump.Host.ID
	app := New()
	app.Settings.VerifyHostKeys = false
	app.Hosts = []domain.Host{jump.Host, host}
	reservation, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := reservation.Addr().(*net.TCPAddr).Port
	_ = reservation.Close()
	app.Ports = []domain.PortForward{{ID: "forward", HostID: host.ID, LocalPort: port, RemoteHost: "service.internal", RemotePort: 1234}}
	defer app.StopAllPortForwards()
	app.StartPortForward("forward")
	deadline := time.Now().Add(3 * time.Second)
	for !app.PortRunning("forward") {
		if app.PortFailed("forward") || time.Now().After(deadline) {
			t.Fatalf("forward failed to start: %s", app.PortStatus("forward"))
		}
		time.Sleep(5 * time.Millisecond)
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	const payload = "through two SSH hops"
	if _, err := io.WriteString(conn, payload); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, len(greeting+payload))
	if _, err := io.ReadFull(conn, data); err != nil || string(data) != greeting+payload {
		t.Fatalf("forward output=%q err=%v", data, err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for {
		stats := app.portStats("forward")
		if stats.latency.State == sshTransport.LatencyMeasured &&
			stats.sent == int64(len(payload)) && stats.received == int64(len(data)) {
			if stats.latency.RTT < 20*time.Millisecond || jump.KeepAlives.Load() != 0 {
				t.Fatalf("latency did not measure the final SSH host: %+v", stats.latency)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("forward did not report latency and live byte counts: %+v", stats)
		}
		time.Sleep(5 * time.Millisecond)
	}
	app.Section = SectionPorts
	tt := ui.NewTester(app.View, 1000, 680)
	if !tt.HasText("SSH latency:") || !tt.HasText("Forwarded traffic") ||
		!tt.HasText(app.T("Received %s · Sent %s", formatBytes(int64(len(data))), formatBytes(int64(len(payload))))) {
		t.Fatal("the running card did not show latency and traffic")
	}
	app.StopPortForward("forward")
	if stats := app.portStats("forward"); stats.running || !stats.hasTraffic ||
		stats.sent != int64(len(payload)) || stats.received != int64(len(data)) {
		t.Fatalf("stopping the forward did not preserve its final totals: %+v", stats)
	}
	tt.Frame()
	if tt.HasText("SSH latency:") || !tt.HasText("Last run traffic") {
		t.Fatal("the stopped card did not retain the traffic or hid the wrong metric")
	}
	app.StartPortForward("forward")
	deadline = time.Now().Add(3 * time.Second)
	for !app.PortRunning("forward") {
		if app.PortFailed("forward") || time.Now().After(deadline) {
			t.Fatalf("forward failed to restart: %s", app.PortStatus("forward"))
		}
		time.Sleep(5 * time.Millisecond)
	}
	if stats := app.portStats("forward"); stats.sent != 0 || stats.received != 0 {
		t.Fatalf("restarting a rule did not reset its counters: %+v", stats)
	}
}
