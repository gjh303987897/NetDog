package monitor

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestResourceInventory(t *testing.T) {
	for _, test := range []struct {
		platform string
		kind     Inspection
		command  string
		out      string
		entry    InventoryEntry
		context  string
	}{
		{"linux", Services, "systemctl list-units", "example.service loaded active running A test service\n",
			InventoryEntry{"example.service", "active / running", "A test service"}, ""},
		{"darwin", Services, "launchctl list", "PID\tStatus\tLabel\n792\t-9\tcom.example.app\n",
			InventoryEntry{"com.example.app", "-9", "PID 792"}, ""},
		{"windows", Services, "powershell.exe", `{"entries":[{"name":"WinRM","status":"Running","detail":"远程管理"}]}`,
			InventoryEntry{"WinRM", "Running", "远程管理"}, ""},
		{"linux", DockerContainers, "docker container ls --all", `{"ID":"abc123","Names":"web","Image":"nginx","Status":"Exited (0)","Ports":"80/tcp"}`,
			InventoryEntry{"web", "Exited (0)", "nginx · abc123 · 80/tcp"}, ""},
		{"darwin", DockerImages, "docker image ls", `{"ID":"abc123","Repository":"nginx","Tag":"stable","Size":"50MB"}`,
			InventoryEntry{"nginx:stable", "50MB", "abc123"}, ""},
		{"linux", KubernetesPods, "kubectl get pods", "production\nworker-ef123 0/1 CrashLoopBackOff 4 10m 10.0.1.1 node-1\n",
			InventoryEntry{"worker-ef123", "CrashLoopBackOff", "0/1"}, "production"},
		{"linux", KubernetesDeployments, "kubectl get deployments", "production\nworker 1/2 2 1 10m worker alpine app=worker\n",
			InventoryEntry{"worker", "", "1/2"}, "production"},
		{"windows", KubernetesServices, "powershell.exe", "production\r\nworker ClusterIP 10.0.0.4 <none> 80/TCP 1d app=worker\r\n",
			InventoryEntry{"worker", "ClusterIP", "10.0.0.4 · 80/TCP"}, "production"},
		{"linux", KubernetesNodes, "kubectl get nodes", "production\nnode-1 Ready control-plane 7d v1.31.0 10.0.0.1 <none>\n",
			InventoryEntry{"node-1", "Ready", "control-plane · v1.31.0"}, "production"},
	} {
		t.Run(test.platform+"/"+string(test.kind), func(t *testing.T) {
			c := New(func(_ context.Context, command string) ([]byte, error) {
				if !strings.Contains(command, test.command) {
					t.Fatalf("wrong command for %s: %s", test.kind, command)
				}
				return []byte(test.out), nil
			}, test.platform)
			got, err := c.Inspect(context.Background(), test.kind)
			if err != nil || got.At.IsZero() || got.Context != test.context || !reflect.DeepEqual(got.Entries, []InventoryEntry{test.entry}) {
				t.Fatalf("inspection = %+v, %v", got, err)
			}
		})
	}
}

type inspectionExitCode int

func (e inspectionExitCode) Error() string   { return "command failed" }
func (e inspectionExitCode) ExitStatus() int { return int(e) }

func TestResourceInventoryUnavailableAndEmpty(t *testing.T) {
	for _, test := range []struct {
		kind Inspection
		out  string
		err  error
	}{
		{Tmux, "error connecting to /tmp/tmux-1000/default (No such file or directory)", nil},
		{Tmux, "error connecting to /tmp/tmux-1000/default (Permission denied)", inspectionExitCode(1)},
		{KubernetesPods, "Error from server (Forbidden): pods is forbidden", inspectionExitCode(1)},
	} {
		c := New(func(context.Context, string) ([]byte, error) {
			return []byte(test.out), inspectionExitCode(1)
		}, "linux")
		got, err := c.Inspect(context.Background(), test.kind)
		if test.err == nil {
			if err != nil || got.At.IsZero() || len(got.TmuxSessions) != 0 {
				t.Fatalf("expected empty tmux inventory: %+v, %v", got, err)
			}
		} else if !errors.Is(err, test.err) || !strings.Contains(err.Error(), test.out) {
			t.Fatalf("missing failure detail: %v", err)
		}
	}

	c := New(func(context.Context, string) ([]byte, error) {
		return nil, inspectionExitCode(127)
	}, "linux")
	_, err := c.Inspect(context.Background(), DockerContainers)
	var missing *MissingToolError
	if !errors.As(err, &missing) || missing.Tool != "docker" {
		t.Fatalf("missing Docker diagnosis: %v", err)
	}
}

func TestTmuxSessionsInventoryLimit(t *testing.T) {
	c := New(func(context.Context, string) ([]byte, error) {
		return []byte("3\t2\tManual session\n" + strings.Repeat("1\t0\tdetached\n", inspectLimit)), nil
	}, "linux")
	got, err := c.Inspect(context.Background(), Tmux)
	if err != nil || !got.Limited || len(got.TmuxSessions) != inspectLimit || got.TmuxSessions[0] != (TmuxSession{"Manual session", 3, 2}) {
		t.Fatalf("tmux list: %d entries, capped %t, err %v", len(got.TmuxSessions), got.Limited, err)
	}
}
