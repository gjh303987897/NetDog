package proxmox

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func TestGuestMaintenanceReadsEffectivePermissionsAndCurrentNode(t *testing.T) {
	const upid = "UPID:pve-b:00000001:00000001:6789ABCD:hastart:101:operator@pve!netdog:"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "PVEAPIToken=operator@pve!netdog=test-secret" {
			t.Error("request missing authentication")
			http.Error(w, "", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api2/json/cluster/resources":
			if r.URL.Query().Get("type") != "vm" {
				t.Error("guest lookup should scope the inventory")
			}
			_, _ = io.WriteString(w, `{"data":[{"type":"qemu","vmid":101,"node":"pve-b","status":"stopped","template":0,"tags":"lab;nas"}]}`)
		case "/api2/json/access/permissions":
			if r.URL.Query().Get("path") != "/vms/101" {
				t.Error("checked permissions on the wrong ACL path")
			}
			_, _ = io.WriteString(w, `{"data":{"/vms/101":{"VM.PowerMgmt":0,"VM.Audit":1}}}`)
		case "/api2/json/nodes/pve-b/qemu/101/status/start":
			if r.Method != http.MethodPost {
				t.Error("expected a POST for the power action")
			}
			_, _ = io.WriteString(w, `{"data":"`+upid+`"}`)
		case "/api2/json/nodes/pve-b/tasks/" + upid + "/status":
			_, _ = io.WriteString(w, `{"data":{"status":"stopped","exitstatus":"OK"}}`)
		default:
			t.Errorf("unexpected maintenance request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := New(testConnection(server), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx := t.Context()
	guest, err := client.ResolveGuest(ctx, Resource{Type: "qemu", VMID: 101, Node: "pve-a"})
	if err != nil || guest.Node != "pve-b" || guest.Template || guest.Tags != "lab;nas" {
		t.Fatalf("guest is not on the current node: %+v (%v)", guest, err)
	}
	if allowed, err := client.GuestCanPower(ctx, guest); err != nil || !allowed {
		t.Fatalf("a non-propagating privilege was not recognized: %v", err)
	}
	task, err := client.GuestPower(ctx, guest, PowerStart)
	if err != nil || task.UPID != upid || task.Type != "hastart" {
		t.Fatalf("invalid start task: %+v (%v)", task, err)
	}
	status, err := client.TaskStatus(ctx, task)
	if err != nil || status.Running() || status.ExitStatus != "OK" {
		t.Fatalf("invalid terminal status: %+v (%v)", status, err)
	}
}

func TestMatchPowerTaskDoesNotGuessBetweenTokensOrDuplicateTasks(t *testing.T) {
	start := time.Unix(1730000000, 0)
	guest := Resource{Type: "qemu", VMID: 101, Node: "pve-a"}
	task := Task{UPID: "UPID:pve-a:1", Node: "pve-a", GuestID: "101", StartTime: start.Unix(),
		Type: "qmstart", User: "operator@pve", TokenID: "netdog"}
	other := task
	other.UPID, other.TokenID = "UPID:pve-a:2", "other-token"
	if match, ok := MatchPowerTask([]Task{task, other}, guest, PowerStart, "operator@pve!netdog", start); !ok || match.UPID != task.UPID {
		t.Fatal("the worker for the requesting token was not found")
	}
	other.TokenID = "netdog"
	if _, ok := MatchPowerTask([]Task{task, other}, guest, PowerStart, "operator@pve!netdog", start); ok {
		t.Fatal("an ambiguous task was reported as confirmed")
	}
	other.StartTime = start.Add(time.Minute).Unix()
	if _, ok := MatchPowerTask([]Task{other}, guest, PowerStart, "operator@pve!netdog", start); ok {
		t.Fatal("a task created after the request could not have been its result")
	}
}

func TestGuestInsightsDistinguishIncompleteInventory(t *testing.T) {
	const lxcPath = "/api2/json/nodes/pve-a/lxc/102"
	const failed = "UPID:pve-b:00000001:00000001:6789ABCD:vzdump::root@pam:"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api2/json/nodes/pve-a/rrddata":
			_, _ = io.WriteString(w, `{"data":[{"time":2,"memtotal":16384,"memused":8192.5,"roottotal":65536,"rootused":32768.5,"iowait":0.01}]}`)
		case lxcPath + "/rrddata":
			if r.URL.Query().Get("timeframe") != "week" {
				t.Error("wrong RRD period")
			}
			_, _ = io.WriteString(w, `{"data":[{"time":2,"cpu":0.5,"mem":8000.5},{"time":1,"cpu":null}]}`)
		case lxcPath + "/snapshot":
			_, _ = io.WriteString(w, `{"data":[{"name":"current"},{"name":"before-upgrade","snaptime":1730000000}]}`)
		case lxcPath + "/interfaces":
			_, _ = io.WriteString(w, `{"data":[{"inet":"127.0.0.1/8"},{"inet":"10.0.0.2/24","ip-addresses":[{"ip-address":"10.0.0.2"},{"ip-address":"fd00::2"},{"ip-address":"fe80::2"}]}]}`)
		case "/api2/json/nodes/pve-a/storage/local/content":
			if r.URL.Query().Get("content") != "backup" || r.URL.Query().Get("vmid") != "102" {
				t.Error("backup query was not limited to the selected guest")
			}
			_, _ = io.WriteString(w, `{"data":[{"volid":"local:backup/older","ctime":10,"size":10},{"volid":"local:backup/latest","ctime":15,"size":20}]}`)
		case "/api2/json/nodes/pve-b/storage/backup/content":
			w.WriteHeader(http.StatusForbidden)
		case "/api2/json/nodes/pve-a/tasks":
			if r.URL.Query().Get("typefilter") != "vzdump" || r.URL.Query().Get("errors") != "1" {
				t.Error("unexpected backup task filter")
			}
			_, _ = io.WriteString(w, `{"data":[]}`)
		case "/api2/json/cluster/tasks":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []Task{{UPID: failed, Node: "pve-b", Type: "vzdump", Status: "job errors", StartTime: 1730000000}}})
		case "/api2/json/nodes/pve-b/tasks/" + failed + "/log":
			_, _ = io.WriteString(w, `{"data":[{"n":1,"t":"ERROR: Backup of VM 102 failed - storage full"}],"total":1}`)
		default:
			t.Errorf("unexpected insights request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := New(testConnection(server), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	guest := Resource{Node: "pve-a", Type: "lxc", VMID: 102}
	if history, err := client.History(t.Context(), guest, "week"); err != nil || len(history) != 2 ||
		history[0].CPU != nil || history[1].CPU == nil || *history[1].CPU != 0.5 {
		t.Fatalf("unexpected historical points: %+v (%v)", history, err)
	}
	if history, err := client.History(t.Context(), Resource{Node: guest.Node, Type: "node"}, "day"); err != nil || len(history) != 1 ||
		history[0].Memory == nil || *history[0].Memory != 8192.5 || history[0].DiskUsed == nil || *history[0].DiskUsed != 32768.5 {
		t.Fatalf("node and guest RRD fields were treated as the same schema: %+v (%v)", history, err)
	}
	if snapshots, err := client.Snapshots(t.Context(), guest); err != nil || len(snapshots) != 1 || snapshots[0].Name != "before-upgrade" {
		t.Fatalf("unexpected snapshots: %+v (%v)", snapshots, err)
	}
	if addresses, err := client.GuestAddresses(t.Context(), guest); err != nil || !slices.Equal(addresses, []string{"10.0.0.2", "fd00::2"}) {
		t.Fatalf("unexpected guest addresses: %+v (%v)", addresses, err)
	}
	result := client.BackupInventory(t.Context(), guest, []Resource{
		{Node: "pve-a", Type: "storage", Storage: "local", Content: "iso,backup"},
		{Node: "pve-b", Type: "storage", Storage: "backup", Content: "backup", Shared: true},
		{Node: "pve-c", Type: "storage", Storage: "backup", Content: "backup", Shared: true},
		{Node: "pve-c", Type: "storage", Storage: "images", Content: "images"},
	})
	if result.Latest == nil || result.Latest.Volume != "local:backup/latest" ||
		!result.Partial || result.Checked != 1 || result.Denied != 1 {
		t.Fatalf("expected a partial backup summary: %+v", result)
	}
	if failure, err := client.LatestBackupFailure(t.Context(), guest); err != nil || failure == nil || failure.UPID != failed {
		t.Fatalf("the cluster backup failure was not attributed from the guest's log: %+v (%v)", failure, err)
	}
}
