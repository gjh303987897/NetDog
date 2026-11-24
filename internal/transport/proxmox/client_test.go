package proxmox

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"netdog/internal/domain"
)

const testUPID = "UPID:pve-a:00000001:00000001:6789ABCD:vzdump:101:root@pam:"

func testConnection(server *httptest.Server) domain.ProxmoxConnection {
	return domain.ProxmoxConnection{
		Endpoint: server.URL, TokenID: "operator@pve!netdog", TokenSecret: "test-secret",
		CA: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})),
	}
}

func TestProxmoxReadAPI(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "PVEAPIToken=operator@pve!netdog=test-secret" {
			t.Error("expected a read-only request authenticated with the API token")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api2/json/cluster/resources":
			_, _ = io.WriteString(w, `{"data":[
				{"id":"node/pve-a","node":"pve-a","type":"node","status":"online","maxcpu":16,"cpu":0.125},
				{"id":"qemu/101","node":"pve-a","type":"qemu","vmid":101,"name":"NAS","status":"running","mem":1234,"maxmem":5678},
				{"id":"lxc/102","node":"pve-a","type":"lxc","vmid":102,"name":"Tools","status":"stopped","maxcpu":0.5},
				{"id":"storage/pve-a/local","node":"pve-a","type":"storage","storage":"local","disk":2000,"maxdisk":4000},
				{"id":"pool/pool-a","type":"pool"}]}`)
		case "/api2/json/nodes/pve-a/tasks":
			if r.URL.Query().Get("vmid") != "101" || r.URL.Query().Get("source") != "all" {
				t.Error("node task list was not scoped to the selected guest")
			}
			_, _ = io.WriteString(w, `{"data":[{"upid":"`+testUPID+`","node":"pve-a","type":"vzdump","id":"101","status":"ERROR","starttime":1730000000}]}`)
		case "/api2/json/nodes/pve-a/tasks/" + testUPID + "/log":
			switch r.URL.Query().Get("start") {
			case "0":
				lines := make([]LogLine, LogPageSize)
				for i := range lines {
					lines[i] = LogLine{Number: i + 1, Text: "backup log"}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": lines, "total": "201"})
			case "200":
				_, _ = io.WriteString(w, `{"data":[{"n":201,"t":"ERROR: backup failed"}],"total":201}`)
			default:
				t.Error("wrong task log offset")
				w.WriteHeader(http.StatusBadRequest)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	config := testConnection(server)
	client, err := New(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx := t.Context()
	resources, err := client.Resources(ctx)
	if err != nil || len(resources) != 4 {
		t.Fatalf("could not read nodes, guests and storage: %v", err)
	}
	for _, r := range resources {
		if r.Type == "qemu" && (r.GuestKey() != "qemu/101" || r.Memory == nil || *r.Memory != 1234) {
			t.Fatal("guest VMID or memory was not decoded")
		}
		if r.Type == "lxc" && r.Memory != nil {
			t.Fatal("missing stopped container statistics were reported as zero")
		}
	}
	tasks, err := client.Tasks(ctx, "pve-a", 101)
	if err != nil || len(tasks) != 1 || tasks[0].Status != "ERROR" {
		t.Fatalf("could not read guest task: %v", err)
	}
	first, err := client.TaskLog(ctx, tasks[0], 0)
	if err != nil || !first.More || len(first.Lines) != LogPageSize {
		t.Fatalf("could not read first log page: %v", err)
	}
	last, err := client.TaskLog(ctx, tasks[0], LogPageSize)
	if err != nil || last.More || len(last.Lines) != 1 || last.Lines[0].Text != "ERROR: backup failed" {
		t.Fatalf("could not read last log page: %v", err)
	}
}

func TestProxmoxTLSAndRedirects(t *testing.T) {
	var requests atomic.Int32
	redirect := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("the API client followed a redirect to a different endpoint")
	}))
	defer redirect.Close()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Redirect(w, r, redirect.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	config := testConnection(server)
	trusted := config.CA
	config.CA = ""
	client, err := New(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Resources(t.Context()); !errors.Is(err, ErrTLS) || requests.Load() != 0 {
		t.Fatalf("untrusted certificate was not rejected before sending credentials: %v", err)
	}
	client.Close()

	config.CA, config.Endpoint = trusted, "https://not-in-certificate.test:8006"
	client, err = New(config, func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Resources(t.Context()); !errors.Is(err, ErrTLS) || requests.Load() != 0 {
		t.Fatalf("custom CA or SSH dialer bypassed host verification: %v", err)
	}
	client.Close()

	config.Endpoint = server.URL
	client, err = New(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	var response HTTPError
	_, err = client.Resources(t.Context())
	if !errors.As(err, &response) || response.Status != http.StatusTemporaryRedirect || requests.Load() != 1 {
		t.Fatalf("redirect was not returned as a failure: %v", err)
	}
}

func TestProxmoxConsoleURLUsesCurrentNodeAndSeparateLogin(t *testing.T) {
	for _, tc := range []struct{ kind, console, viewer string }{{"qemu", "kvm", "novnc"}, {"lxc", "lxc", "xtermjs"}} {
		guest := Resource{VMID: 101, Type: tc.kind, Node: "pve-b", Name: "Test & extra=1"}
		link, err := ConsoleURL("pve.internal", guest)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		query := parsed.Query()
		if parsed.Scheme != "https" || parsed.Host != "pve.internal:8006" ||
			query.Get("console") != tc.console || query.Get("node") != "pve-b" || query.Get("vmid") != "101" ||
			query.Get("vmname") != guest.Name || query.Get(tc.viewer) != "1" || query.Has("extra") || strings.Contains(link, "token") {
			t.Fatalf("unexpected guest console URL: %s", link)
		}
	}
}
