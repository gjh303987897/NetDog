package monitor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"text/template"
)

// Use the same JSON representation and missing-key semantics as kubectl's
// Go template printer. Both the command projection and its parser are exercised.
func kubeFixtureProjection(t *testing.T, command, fixture string) []byte {
	t.Helper()
	_, format, found := strings.Cut(command, "'go-template=")
	format, _, closed := strings.Cut(format, "'")
	if !found || !closed {
		t.Fatalf("no template in %s", command)
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(fixture), &object); err != nil {
		t.Fatal(err)
	}
	projection := template.Must(template.New("kube").Option("missingkey=default").Parse(format))
	var out bytes.Buffer
	if err := projection.Execute(&out, object); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestKubernetesPodsWithNamespaceFallbackAndMetrics(t *testing.T) {
	const pod = `{"items":[{"metadata":{"name":"web","namespace":"apps","uid":"app-1","creationTimestamp":"2026-12-04T10:00:00Z"},
	"spec":{"nodeName":"worker","containers":[{"name":"web","resources":{"limits":{"cpu":"250m","memory":"128Mi"}}},{"name":"proxy"}],"initContainers":[{"name":"init"}]},
	"status":{"phase":"Running","conditions":[{"type":"Ready","status":"False"}],"containerStatuses":[{"name":"web","restartCount":4,
	"state":{"waiting":{"reason":"CrashLoopBackOff"}},"lastState":{"terminated":{"reason":"OOMKilled","exitCode":137}}}],
	"initContainerStatuses":[{"name":"init","state":{"terminated":{"reason":"Completed","exitCode":0}}}]}}]}`
	const metrics = `{"items":[{"metadata":{"name":"web","namespace":"apps"},"timestamp":"2026-12-04T10:00:15Z",
	"containers":[{"name":"web","usage":{"cpu":"50000000n","memory":"32Mi"}},{"name":"proxy","usage":{"cpu":"1000000n","memory":"1Mi"}}]}]}`
	for _, unavailable := range []bool{false, true} {
		c := New(func(_ context.Context, cmd string) ([]byte, error) {
			switch {
			case strings.Contains(cmd, "'config' 'view'"):
				return []byte("k3s-dev\napps"), nil
			case !strings.Contains(cmd, "'--context' 'k3s-dev'"):
				return nil, fmt.Errorf("current context not carried forward")
			case strings.Contains(cmd, "'get' 'events'"):
				return kubeFixtureProjection(t, cmd, `{"items":[]}`), nil
			case strings.Contains(cmd, "'get' 'pods'") && strings.Contains(cmd, "'--all-namespaces'"):
				return []byte("Error from server (Forbidden): pods cannot be listed at cluster scope"), inspectionExitCode(1)
			case strings.Contains(cmd, "'get' 'pods'") && strings.Contains(cmd, "'--namespace' 'apps'"):
				return kubeFixtureProjection(t, cmd, pod), nil
			case strings.Contains(cmd, "'--raw'") && strings.Contains(cmd, "/namespaces/apps/pods"):
				if unavailable {
					return []byte("Error from server (ServiceUnavailable): Metrics API down"), inspectionExitCode(1)
				}
				return []byte(metrics), nil
			}
			return nil, fmt.Errorf("unexpected command %s", cmd)
		}, "linux")
		got, err := c.Inspect(context.Background(), KubernetesPods)
		if err != nil || got.Kubernetes.Pods.Namespace != "apps" || len(got.Kubernetes.Pods.Items) != 1 {
			t.Fatalf("namespace fallback: %+v, %v", got.Kubernetes, err)
		}
		p := got.Kubernetes.Pods.Items[0]
		if !p.Unhealthy() || p.Status() != "CrashLoopBackOff" || p.Restarts() != 4 || len(p.Containers) != 3 ||
			p.Containers[0].LastExit != "OOMKilled" || p.Containers[0].LastExitCode != "137" || p.Containers[2].ExitCode != "0" {
			t.Fatalf("Pod status: %+v", p)
		}
		sample := p.TotalUsage()
		if unavailable {
			if sample != nil || !strings.Contains(got.Kubernetes.MetricsError, "ServiceUnavailable") {
				t.Fatalf("missing partial availability: %+v", got.Kubernetes)
			}
		} else if sample == nil || math.Abs(sample.Usage.CPU-0.051) > 1e-9 || sample.Usage.Memory != 33<<20 {
			t.Fatalf("Pod sample: %+v", sample)
		}
	}
}

func TestKubernetesEventProjectionKeepsNewest(t *testing.T) {
	var events []map[string]any
	for i := 0; i < 503; i++ {
		events = append(events, map[string]any{
			"metadata":       map[string]any{"namespace": "default", "creationTimestamp": fmt.Sprintf("2026-12-04T00:%02d:%02dZ", i/60, i%60)},
			"involvedObject": map[string]string{"kind": "Pod", "name": fmt.Sprintf("pod-%d", i)},
			"message":        "调度失败\tback-off\nwith \"quotes\"", "reason": "FailedScheduling", "count": 3,
		})
	}
	body, err := json.Marshal(map[string]any{"items": events})
	if err != nil {
		t.Fatal(err)
	}
	c := New(func(_ context.Context, command string) ([]byte, error) {
		if !strings.Contains(command, "'--field-selector=type=Warning' '--sort-by=.metadata.creationTimestamp'") {
			return nil, fmt.Errorf("missing warning filter or sort")
		}
		return kubeFixtureProjection(t, command, string(body)), nil
	}, "linux")
	client := &kubernetesClient{collector: c, slots: make(chan struct{}, 1)}
	section := client.events(context.Background())
	if section.Error != "" || !section.Limited || len(section.Items) != 500 || section.Items[0].Object != "pod-502" || section.Items[499].Object != "pod-3" ||
		section.Items[0].Count != 3 || section.Items[0].Message != events[0]["message"] {
		t.Fatalf("events: count=%d, limited=%t, error=%s", len(section.Items), section.Limited, section.Error)
	}
}

func TestKubernetesEndpointAndVolumeCoverage(t *testing.T) {
	c := New(func(_ context.Context, cmd string) ([]byte, error) {
		switch {
		case strings.Contains(cmd, "endpointslices.discovery.k8s.io"):
			return kubeFixtureProjection(t, cmd, `{"items":[{"metadata":{"namespace":"apps"}},
			{"metadata":{"namespace":"apps","labels":{"kubernetes.io/service-name":"web"}},"endpoints":[{"addresses":["10.0.0.1","fd00::1"],"targetRef":{"uid":"pod-1"}},
			{"addresses":["10.0.0.2"],"conditions":{"ready":false}},{"addresses":["10.0.0.3"],"conditions":{"terminating":true}}]},
			{"metadata":{"namespace":"apps","labels":{"kubernetes.io/service-name":"web"}},"endpoints":[{"addresses":["fd00::1"],"targetRef":{"uid":"pod-1"}}]}]}`), nil
		case strings.Contains(cmd, "'get' 'pods'"):
			return kubeFixtureProjection(t, cmd, `{"items":[{"metadata":{"namespace":"apps"},"spec":{"nodeName":"a","volumes":[{"emptyDir":{}},{"persistentVolumeClaim":{"claimName":"shared"}}]}},
			{"metadata":{"namespace":"apps"},"spec":{"nodeName":"b","volumes":[{"persistentVolumeClaim":{"claimName":"shared"}}]}}]}`), nil
		case strings.Contains(cmd, "/nodes/a/proxy/stats/summary"):
			return []byte(`{"pods":[{"volume":[{"pvcRef":{"namespace":"apps","name":"shared"},"usedBytes":900,"capacityBytes":1000,"time":"2026-12-04T10:00:00Z"}]}]}`), nil
		case strings.Contains(cmd, "/nodes/b/proxy/stats/summary"):
			return []byte("(Forbidden)"), inspectionExitCode(1)
		}
		return nil, fmt.Errorf("unexpected command %s", cmd)
	}, "linux")
	client := &kubernetesClient{collector: c, slots: make(chan struct{}, 4)}
	services := KubernetesSection[KubeService]{Namespace: "apps", Items: []KubeService{{Namespace: "apps", Name: "web"}, {Namespace: "apps", Name: "external", Type: "ExternalName"}}}
	if issue := client.serviceEndpoints(context.Background(), &services); issue != "" || services.Items[0].Backends != 3 || services.Items[0].Ready != 1 || services.Items[1].HasEndpoints {
		t.Fatalf("EndpointSlice counts: %+v, %s", services, issue)
	}
	volumes := KubernetesSection[KubeVolume]{Namespace: "apps", Items: []KubeVolume{{Namespace: "apps", Name: "shared", Phase: "Bound"}}}
	partial, issue := client.volumeUsage(context.Background(), &volumes)
	if sample := volumes.Items[0].Usage; !partial || issue == "" || sample == nil || sample.Used != 900 || sample.Capacity != 1000 {
		t.Fatalf("PVC partial sample: %+v, %t, %s", sample, partial, issue)
	}
}

func TestKubernetesCommandKeepsArgumentsLiteral(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "k3s"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	contextName := `remote's cluster; $(printf altered)`
	format := `go-template={{ index .metadata.labels "foo/bar" }}`
	out, err := LocalExec(context.Background(), kubernetesCommand("linux", []string{"--context", contextName, "-o", format}))
	if want := strings.Join([]string{"kubectl", "--context", contextName, "-o", format, ""}, "\n"); err != nil || string(out) != want {
		t.Fatalf("literal arguments = %q, %v", out, err)
	}
}
