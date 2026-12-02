package app

import (
	"context"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh/knownhosts"

	"netdog/internal/domain"
	"netdog/internal/store"
	"netdog/internal/testutil/sshtest"
)

const proxmoxTestTask = "UPID:pve-a:00000001:00000001:6789ABCD:vzdump:101:root@pam:"

func startProxmoxTestAPI(t *testing.T) domain.ProxmoxConnection {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "PVEAPIToken=netdog@pve!audit=test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api2/json/cluster/resources":
			_, _ = io.WriteString(w, `{"data":[
				{"type":"node","id":"node/pve-a","node":"pve-a","status":"online"},
				{"type":"qemu","id":"qemu/101","vmid":101,"name":"NAS","node":"pve-a","status":"running","cpu":0.32},
				{"type":"lxc","id":"lxc/102","vmid":102,"name":"CI","node":"pve-a","status":"stopped"}]}`)
		case "/api2/json/cluster/tasks", "/api2/json/nodes/pve-a/tasks":
			_, _ = io.WriteString(w, `{"data":[{"upid":"`+proxmoxTestTask+`","node":"pve-a","type":"vzdump","id":"101","starttime":1730000000,"endtime":1730000003,"status":"ERROR"}]}`)
		case "/api2/json/nodes/pve-a/tasks/" + proxmoxTestTask + "/log":
			_, _ = io.WriteString(w, `{"data":[{"n":1,"t":"ERROR: backup target is full"}],"total":1}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return domain.ProxmoxConnection{
		ID: "lab", Name: "PVE Lab", Endpoint: server.URL, TokenID: "netdog@pve!audit", TokenSecret: "test-token",
		CA: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})),
	}
}

func TestProxmoxWorkspace(t *testing.T) {
	config := startProxmoxTestAPI(t)
	for _, layout := range []struct {
		name, platform, language string
		width, height            int
	}{
		{"desktop", "", domain.LanguageEnglish, 1120, 760},
		{"phone", "android", domain.LanguageChinese, 360, 760},
		{"iPad", "ios", domain.LanguageEnglish, 1024, 768},
	} {
		t.Run(layout.name, func(t *testing.T) {
			s, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := s.SaveProxmoxConnections([]domain.ProxmoxConnection{config}); err != nil {
				t.Fatal(err)
			}
			a := New()
			t.Cleanup(a.CloseAll)
			if layout.platform != "" {
				a.MobileWindowOptions(layout.platform)
			}
			if err := a.AttachStore(s); err != nil {
				t.Fatal(err)
			}
			a.Settings.Language = layout.language
			a.Hosts = []domain.Host{domain.NormalizeHost(domain.Host{ID: "guest", Label: "NAS SSH", Hostname: "10.0.0.101"})}
			tt := ui.NewTester(a.View, layout.width, layout.height)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(a.T(label)); err != nil {
					t.Fatal(err)
				}
			}
			click("Manage Proxmox VE")
			click(config.Name)
			var session *proxmoxSession
			waitSSHState(t, a, func() bool {
				session = a.proxmox.sessions[a.Active]
				return session != nil && session.client != nil
			})
			tt.Frame()
			click("101 · NAS")
			click("None")
			if err := tt.ChooseMenuItem(a.Hosts[0].Label + " · " + a.Hosts[0].Address()); err != nil {
				t.Fatal(err)
			}
			if _, ok := tt.Find(a.T("Open SFTP")); !ok {
				t.Fatal("a linked guest did not expose the SFTP action")
			}
			configs, err := s.LoadProxmoxConnections()
			if err != nil || len(configs) != 1 || configs[0].GuestHosts["qemu/101"] != "guest" {
				t.Fatalf("guest SSH link was not persisted: %v", err)
			}
			click("Open console in browser")
			opened := tt.OpenedURLs()
			if len(opened) != 1 {
				t.Fatal("no guest console URL was opened")
			}
			u, err := url.Parse(opened[0])
			if err != nil || u.Query().Get("node") != "pve-a" || u.Query().Get("vmid") != "101" {
				t.Fatalf("console action did not use the selected guest: %v", err)
			}
			click("Recent tasks")
			waitSSHState(t, a, func() bool { return len(session.tasks) == 1 })
			tt.Frame()
			click(a.T("View task log for %s", "vzdump · 101"))
			waitSSHState(t, a, func() bool { return len(session.log.Lines) == 1 })
			tt.Frame()
			if !tt.HasText("ERROR: backup target is full") {
				t.Fatal("the selected backup log does not appear in the native view")
			}
			secondConfig := config
			secondConfig.Name = "PVE Backup"
			a.stateMu.Lock()
			a.connectProxmox(secondConfig)
			other := a.proxmox.sessions[a.Active]
			a.stateMu.Unlock()
			waitSSHState(t, a, func() bool { return other.client != nil })
			tt.Frame()
			if tt.HasText("ERROR: backup target is full") || !tt.HasText("101 · NAS") {
				t.Fatal("the second PVE tab did not open its own inventory")
			}
			pickSessionTab(t, tt, a, config.Name)
			if !tt.HasText("ERROR: backup target is full") {
				t.Fatal("switching tabs lost the first session's open task log")
			}
			pickSessionTab(t, tt, a, secondConfig.Name)
			click("Disconnect")
			tt.Frame()
			if !tt.HasText("ERROR: backup target is full") {
				t.Fatal("closing one PVE connection affected the other")
			}
		})
	}
}

func TestProxmoxAPIThroughSSHJump(t *testing.T) {
	config := startProxmoxTestAPI(t)
	endpoint, err := url.Parse(config.Endpoint)
	if err != nil {
		t.Fatal(err)
	}
	// Use a certificate name distinct from the loopback address. The jump
	// forwards to the API while TLS still checks the configured name.
	apiAddress := net.JoinHostPort("example.com", endpoint.Port())
	jump := sshtest.Start(t, "middle", map[string]string{apiAddress: endpoint.Host})
	jumpAddress := net.JoinHostPort(jump.Host.Hostname, strconv.Itoa(jump.Host.Port))
	savedJump := jump.Host
	savedJump.Hostname, savedJump.JumpHostID = "middle.internal", "outer"
	middleAddress := net.JoinHostPort(savedJump.Hostname, strconv.Itoa(savedJump.Port))
	outer := sshtest.Start(t, "outer", map[string]string{middleAddress: jumpAddress})
	outerAddress := net.JoinHostPort(outer.Host.Hostname, strconv.Itoa(outer.Host.Port))
	known := filepath.Join(t.TempDir(), "known_hosts")
	keys := knownhosts.Line([]string{outerAddress}, outer.Key) + "\n" + knownhosts.Line([]string{middleAddress}, jump.Key) + "\n"
	if err := os.WriteFile(known, []byte(keys), 0o600); err != nil {
		t.Fatal(err)
	}
	a := New()
	t.Cleanup(a.CloseAll)
	a.knownHostsPath, a.Settings.VerifyHostKeys = known, true
	a.Hosts = []domain.Host{outer.Host, savedJump}
	config.Endpoint, config.JumpHostID = "https://"+apiAddress, savedJump.ID
	a.connectProxmox(config)
	id := a.Active
	waitSSHState(t, a, func() bool { return len(a.proxmox.sessions[id].resources) == 3 })
	for _, want := range []struct {
		server  *sshtest.Server
		address string
	}{{outer, middleAddress}, {jump, apiAddress}} {
		select {
		case address := <-want.server.Forwarded:
			if address != want.address {
				t.Fatalf("SSH server forwarded to %q, want %q", address, want.address)
			}
		default:
			t.Fatalf("route did not reach %s", want.address)
		}
	}
	a.CloseSession(id)
	waitSSHState(t, a, func() bool { return outer.Active.Load() == 0 && jump.Active.Load() == 0 })
}

func TestProxmoxFailedConnectionStaysInTab(t *testing.T) {
	config := startProxmoxTestAPI(t)
	config.TokenSecret = "invalid"
	a := New()
	a.Settings.Language = domain.LanguageEnglish
	t.Cleanup(a.CloseAll)
	a.proxmox.connections = []domain.ProxmoxConnection{config}
	a.addSessionTab(domain.Session{ID: "shell", Title: "Existing shell", Local: true})
	a.connectProxmox(config)
	id := a.Active
	waitSSHState(t, a, func() bool {
		session, found := a.session(id)
		return found && session.Status == domain.SessionClosed && session.StatusLabel() == "Failed"
	})
	tt := ui.NewTester(a.View, 1120, 760)
	if !tt.HasText("Proxmox rejected the API token.") {
		t.Fatal("the failed tab did not display its connection error")
	}
	if err := tt.Click("Close " + config.Name); err != nil {
		t.Fatal(err)
	}
	if a.Active != "shell" || len(a.Sessions) != 1 {
		t.Fatal("closing the failed tab did not return to the terminal")
	}
	if len(a.recent.history) != 0 || len(a.recent.pending) != 0 {
		t.Fatal("a failed connection was recorded or left pending after the tab closed")
	}
}

func TestProxmoxRedetectSavedHostThroughJump(t *testing.T) {
	node := sshtest.StartWithExec(t, "pve-a", nil, func(_ context.Context, cmd string) (string, uint32) {
		switch cmd {
		case "uname -s":
			return "Linux\n", 0
		case "pveversion 2>/dev/null":
			return "pve-manager/9.0.1/abcdef\n", 0
		default:
			return "", 127
		}
	})
	saved := node.Host
	saved.Hostname, saved.DetectedOS, saved.OSOverride = "pve-a.internal", domain.HostOSDebian, domain.HostOSLinux
	address := net.JoinHostPort(node.Host.Hostname, strconv.Itoa(node.Host.Port))
	jump := sshtest.Start(t, "jump", map[string]string{net.JoinHostPort(saved.Hostname, strconv.Itoa(saved.Port)): address})
	saved.JumpHostID = jump.Host.ID
	a := New()
	t.Cleanup(a.CloseAll)
	a.Settings.VerifyHostKeys = false
	a.Hosts = []domain.Host{jump.Host, saved}
	a.redetectHostOS(saved)
	waitSSHState(t, a, func() bool { return a.Hosts[1].DetectedOS == domain.HostOSProxmox })
	if a.Hosts[1].IconOS("linux") != domain.HostOSLinux || !isProxmoxHost(a.Hosts[1]) || len(a.Sessions) != 0 {
		t.Fatal("redetection must preserve the manual icon and work without starting a terminal")
	}
}

func TestProxmoxSFTPUsesSavedGuestRoute(t *testing.T) {
	config := startProxmoxTestAPI(t)
	guest := sshtest.Start(t, "guest", nil)
	saved := guest.Host
	saved.Hostname = "guest.internal"
	addr := net.JoinHostPort(guest.Host.Hostname, strconv.Itoa(guest.Host.Port))
	jump := sshtest.Start(t, "jump", map[string]string{net.JoinHostPort(saved.Hostname, strconv.Itoa(saved.Port)): addr})
	saved.JumpHostID = jump.Host.ID
	a := New()
	t.Cleanup(a.CloseAll)
	a.MobileWindowOptions("android")
	a.Settings.VerifyHostKeys = false
	a.Hosts = []domain.Host{jump.Host, saved}
	config.GuestHosts = map[string]string{"qemu/101": saved.ID}
	a.connectProxmox(config)
	pveID := a.Active
	waitSSHState(t, a, func() bool { return a.proxmox.sessions[pveID].client != nil })
	tt := ui.NewTester(a.View, 400, 800)
	for _, label := range []string{"101 · NAS", "Open SFTP"} {
		if err := tt.Click(a.T(label)); err != nil {
			t.Fatal(err)
		}
	}
	waitSSHState(t, a, func() bool { return a.fileManagers[a.Active] != nil })
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	session, exists := a.session(a.Active)
	if a.mobile.page != mobileSessions || a.Section != SectionHosts || !exists || session.HostID != saved.ID ||
		a.proxmox.sessions[pveID] == nil {
		t.Fatal("PVE SFTP did not open the file manager for the saved SSH target")
	}
}
