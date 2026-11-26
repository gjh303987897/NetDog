package app

import (
	"context"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/transport/proxmox"
)

func proxmoxMaintenanceAPI(t *testing.T, handler http.HandlerFunc) domain.ProxmoxConnection {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "PVEAPIToken=netdog@pve!operator=test-token" {
			http.Error(w, "", http.StatusUnauthorized)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	return domain.ProxmoxConnection{
		ID: "cluster", Name: "PVE Lab", Endpoint: server.URL, TokenID: "netdog@pve!operator", TokenSecret: "test-token",
		CA: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})),
	}
}

func TestProxmoxPowerReconnectAndReconcileWithoutResubmission(t *testing.T) {
	const upid = "UPID:pve-b:00000001:00000001:6789ABCD:hastart:101:netdog@pve!operator:"
	var posts, lookup atomic.Int32
	var migrated, granted, running atomic.Bool
	var submittedAt atomic.Int64
	config := proxmoxMaintenanceAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api2/json/cluster/resources":
			node, status := "pve-a", "stopped"
			if migrated.Load() {
				node = "pve-b"
			}
			if running.Load() {
				status = "running"
			}
			_, _ = fmt.Fprintf(w, `{"data":[
				{"id":"qemu/101","type":"qemu","vmid":101,"name":"NAS","node":%q,"tags":"lab;nas","status":%q,"hastate":"started"},
				{"id":"lxc/102","type":"lxc","vmid":102,"name":"CI","node":"pve-a","tags":"lab;ci","status":"running"}
			]}`, node, status)
		case "/api2/json/access/permissions":
			if !granted.Load() {
				_, _ = io.WriteString(w, `{"data":{"/vms/101":{"VM.Audit":1}}}`)
			} else {
				_, _ = io.WriteString(w, `{"data":{"/vms/101":{"VM.Audit":1,"VM.PowerMgmt":0}}}`)
			}
		case "/api2/json/nodes/pve-b/qemu/101/status/start":
			if r.Method != http.MethodPost {
				t.Error("expected POST on the migrated guest's current node")
			}
			posts.Add(1)
			submittedAt.Store(time.Now().Unix())
			// PVE accepted the action, but the client never gets a response.
			panic(http.ErrAbortHandler)
		case "/api2/json/nodes/pve-b/tasks":
			if lookup.Add(1) == 1 {
				http.Error(w, "", http.StatusServiceUnavailable)
				return
			}
			_, _ = fmt.Fprintf(w, `{"data":[{"upid":%q,"node":"pve-b","type":"hastart","id":"101","user":"netdog@pve","tokenid":"operator","starttime":%d,"status":"RUNNING"}]}`, upid, submittedAt.Load())
		case "/api2/json/nodes/pve-b/tasks/" + upid + "/status":
			_, _ = io.WriteString(w, `{"data":{"status":"stopped","exitstatus":"OK"}}`)
		case "/api2/json/nodes/pve-b/tasks/" + upid + "/log":
			_, _ = io.WriteString(w, `{"data":[{"n":1,"t":"Requesting HA start"},{"n":2,"t":"TASK OK"}],"total":2}`)
		default:
			t.Errorf("unexpected PVE request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})
	a := New()
	t.Cleanup(a.CloseAll)
	a.Settings.Language = domain.LanguageEnglish
	a.connectProxmox(config)
	id := a.Active
	s := a.proxmox.sessions[id]
	waitSSHState(t, a, func() bool { return s.client != nil })
	tt := ui.NewTester(a.View, 1120, 900)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Filter by Proxmox tag")
	if err := tt.ChooseMenuItem("nas"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("102 · CI") {
		t.Fatal("the tag filter included a guest without the selected tag")
	}
	click("101 · NAS")
	waitSSHState(t, a, func() bool { return !s.detail.permissionAt.IsZero() })
	tt.Frame()
	click("Start guest")
	if _, found := tt.Find("Confirm power action"); found || posts.Load() != 0 {
		t.Fatal("a read-only token can open a power confirmation")
	}
	granted.Store(true)
	a.stateMu.Lock()
	a.loadProxmoxPermission(s)
	a.stateMu.Unlock()
	waitSSHState(t, a, func() bool { return s.detail.canPower })
	tt.Frame()
	click("Start guest")
	if posts.Load() != 0 {
		t.Fatal("power operation sent before confirmation")
	}
	migrated.Store(true)
	click("Confirm power action")
	waitSSHState(t, a, func() bool {
		p := s.power["qemu/101"]
		return p != nil && p.uncertain && s.client == nil
	})
	tt.Frame()
	click("Reconnect")
	waitSSHState(t, a, func() bool { return s.client != nil && s.request == nil })
	tt.Frame()
	if s.selected != "qemu/101" || s.tagFilter != "nas" || a.Active != id {
		t.Fatal("reconnect lost the active tab, selection or filter")
	}
	click("Check power task")
	waitSSHState(t, a, func() bool { return lookup.Load() == 1 && s.request == nil })
	tt.Frame()
	click("Check power task")
	waitSSHState(t, a, func() bool { return s.power["qemu/101"].task.UPID == upid })
	tt.Frame()
	click("View power task log")
	waitSSHState(t, a, func() bool { return s.power["qemu/101"].status != nil && s.request == nil })
	tt.Frame()
	if !tt.HasText("HA accepted the request. The guest state may take time to change.") ||
		!tt.HasText("TASK OK") || posts.Load() != 1 {
		t.Fatal("final task result was lost or the mutation was resent")
	}
	running.Store(true)
	a.stateMu.Lock()
	a.refreshProxmoxInventory(s)
	a.stateMu.Unlock()
	waitSSHState(t, a, func() bool {
		guest, ok := s.selectedResource()
		return ok && guest.Node == "pve-b" && guest.Status == "running"
	})
}

func TestProxmoxLXCConsoleOpensNativeMobileSessionAfterMigration(t *testing.T) {
	const proxyPath = "/api2/json/nodes/pve-b/lxc/102/"
	const ticket = "test-lxc-ticket"
	var moved atomic.Bool
	finished := make(chan error, 1)
	config := proxmoxMaintenanceAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api2/json/cluster/resources":
			node := "pve-a"
			if moved.Load() {
				node = "pve-b"
			}
			_, _ = fmt.Fprintf(w, `{"data":[{"type":"lxc","vmid":102,"node":%q,"name":"CI","status":"running"}]}`, node)
		case "/api2/json/access/permissions":
			_, _ = io.WriteString(w, `{"data":{"/vms/102":{"VM.Console":0}}}`)
		case proxyPath + "termproxy":
			_, _ = io.WriteString(w, `{"data":{"port":5902,"user":"netdog@pve!operator","ticket":"`+ticket+`"}}`)
		case proxyPath + "vncwebsocket":
			finished <- func() error {
				ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"binary"}})
				if err != nil {
					return err
				}
				defer ws.CloseNow()
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_, login, err := ws.Read(ctx)
				if err != nil || string(login) != "netdog@pve!operator:"+ticket+"\n" {
					return fmt.Errorf("invalid console ticket handshake: %v", err)
				}
				if err := ws.Write(ctx, websocket.MessageBinary, []byte("OKlxc ready\r\n")); err != nil {
					return err
				}
				for {
					_, data, err := ws.Read(ctx)
					if err != nil {
						if ctx.Err() != nil {
							return fmt.Errorf("closing the console tab left the connection open")
						}
						return nil
					}
					if !strings.HasPrefix(string(data), "1:") {
						return fmt.Errorf("unexpected terminal packet")
					}
				}
			}()
		default:
			t.Errorf("unexpected console request to %s", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	a := New()
	t.Cleanup(a.CloseAll)
	a.Settings.Language = domain.LanguageEnglish
	a.MobileWindowOptions("android")
	a.connectProxmox(config)
	management := a.Active
	waitSSHState(t, a, func() bool { return a.proxmox.sessions[management].client != nil })
	tt := ui.NewTester(a.View, 390, 820)
	if err := tt.Click("102 · CI"); err != nil {
		t.Fatal(err)
	}
	waitSSHState(t, a, func() bool { return a.proxmox.sessions[management].request == nil })
	tt.Frame()
	moved.Store(true)
	if err := tt.Click("Open native console"); err != nil {
		t.Fatal(err)
	}
	id := a.Active
	waitSSHState(t, a, func() bool {
		tab, ok := a.session(id)
		return ok && tab.Kind == domain.SessionProxmoxConsole && tab.Status == domain.SessionConnected
	})
	tt.Frame()
	if _, ok := tt.Find("LXC terminal"); !ok {
		t.Fatal("console did not use the native terminal view")
	}
	if err := tt.Click("Close session"); err != nil {
		t.Fatal(err)
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if a.Active != management || a.proxmox.consoles[id] != nil || a.mobile.terminals[id] != nil {
		t.Fatal("closing the native console affected the PVE management tab")
	}
}

func TestProxmoxNodeBindingKeepsLegacyFallback(t *testing.T) {
	s := proxmoxSession{config: domain.ProxmoxConnection{NodeHosts: map[string]string{"pve-b": "secondary"}}}
	legacy := domain.Host{ID: "legacy", Hostname: "pve-a.example"}
	if s.nodeHost("pve-a", legacy) != legacy.ID || s.nodeHost("pve-b", legacy) != "secondary" {
		t.Fatal("legacy and per-node bindings must coexist")
	}
	s.config.NodeHosts["pve-a"] = ""
	if s.nodeHost("pve-a", legacy) != "" {
		t.Fatal("removing a node binding must hide the legacy binding for that node")
	}
}

func TestProxmoxFollowLogMovesToTailAndReadsFinalStatus(t *testing.T) {
	var done atomic.Bool
	config := proxmoxMaintenanceAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api2/json/cluster/resources":
			_, _ = io.WriteString(w, `{"data":[]}`)
		case "/api2/json/nodes/pve-a/tasks/" + proxmoxTestTask + "/status":
			if done.Load() {
				_, _ = io.WriteString(w, `{"data":{"status":"stopped","exitstatus":"ERROR: no space"}}`)
			} else {
				_, _ = io.WriteString(w, `{"data":{"status":"running"}}`)
			}
		case "/api2/json/nodes/pve-a/tasks/" + proxmoxTestTask + "/log":
			total, offset := 205, 5
			if done.Load() {
				total, offset = 207, 7
			}
			_, _ = fmt.Fprintf(w, `{"data":[{"n":%d,"t":%q}],"total":%d}`, total, r.URL.Query().Get("start"), total)
			if start := r.URL.Query().Get("start"); start != "0" && start != "5" && start != fmt.Sprint(offset) {
				t.Error("unexpected log offset")
			}
		default:
			http.NotFound(w, r)
		}
	})
	a := New()
	t.Cleanup(a.CloseAll)
	a.connectProxmox(config)
	s := a.proxmox.sessions[a.Active]
	waitSSHState(t, a, func() bool { return s.client != nil })
	a.stateMu.Lock()
	a.openProxmoxTaskLog(s, proxmox.Task{Node: "pve-a", UPID: proxmoxTestTask, Type: "vzdump"})
	a.stateMu.Unlock()
	waitSSHState(t, a, func() bool {
		return s.logFollow && s.logOffset == 5 && s.logStatus != nil && s.logStatus.Running()
	})
	done.Store(true)
	a.stateMu.Lock()
	a.pollProxmox(s)
	a.stateMu.Unlock()
	waitSSHState(t, a, func() bool {
		return s.logOffset == 7 && s.logStatus != nil && s.logStatus.ExitStatus == "ERROR: no space"
	})
}
