package monitor

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestSystemInventoryAcrossPlatforms(t *testing.T) {
	for _, test := range []struct {
		platform string
		kind     Inspection
		out      string
		process  []Process
		listener []Listener
	}{
		{"linux", Processes, " 43 256 alice task runner\ninvalid row\n", []Process{{43, "task runner", "alice", 256 * 1024}}, nil},
		{"linux", Listeners, "tcp LISTEN 0 128 [::1]:8080 [::]:* users:((\"web app\",pid=43,fd=5))\nudp UNCONN 0 0 0.0.0.0:53 0.0.0.0:*\n", nil,
			[]Listener{{"tcp", "::1", 8080, 43, "web app"}, {"udp", "0.0.0.0", 53, 0, ""}}},
		{"darwin", Listeners, "TCP\np43\ncweb app\nn[::1]:8080\nUDP\np18\ncdns\nn*:53\nn10.0.0.1:30001->1.1.1.1:53\n", nil,
			[]Listener{{"tcp", "::1", 8080, 43, "web app"}, {"udp", "*", 53, 18, "dns"}}},
		{"windows", Processes, `{"processes":[{"pid":43,"name":"服务","memory":4096}]}`, []Process{{43, "服务", "", 4096}}, nil},
		{"windows", Listeners, `{"listeners":[{"pid":43,"name":null,"address":"::","port":8080,"protocol":"tcp"}]}`, nil, []Listener{{"tcp", "::", 8080, 43, ""}}},
	} {
		t.Run(test.platform+"/"+string(test.kind), func(t *testing.T) {
			collector := New(func(_ context.Context, cmd string) ([]byte, error) {
				if test.platform == "windows" && !strings.HasPrefix(cmd, "powershell.exe ") {
					t.Fatalf("expected encoded PowerShell: %q", cmd)
				}
				return []byte(test.out), nil
			}, test.platform)
			got, err := collector.Inspect(context.Background(), test.kind)
			if err != nil || got.At.IsZero() || !reflect.DeepEqual(test.process, got.Processes) || !reflect.DeepEqual(test.listener, got.Listeners) {
				t.Fatalf("inventory = %+v, %v", got, err)
			}
		})
	}
}
