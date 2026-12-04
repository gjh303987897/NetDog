package monitor

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	KubernetesOverview Inspection = "kubernetes-overview"
	KubernetesEvents   Inspection = "kubernetes-events"
	KubernetesStorage  Inspection = "kubernetes-storage"
)

func IsKubernetes(kind Inspection) bool {
	switch kind {
	case KubernetesOverview, KubernetesPods, KubernetesDeployments, KubernetesServices, KubernetesNodes, KubernetesEvents, KubernetesStorage:
		return true
	default:
		return false
	}
}

// KubernetesSection separates missing data from a successful, empty list. An
// empty Namespace on a namespaced resource means all namespaces were queried.
type KubernetesSection[T any] struct {
	Items     []T
	Namespace string
	Error     string
	Limited   bool
}

type KubernetesInventory struct {
	Nodes                                    KubernetesSection[KubeNode]
	Pods                                     KubernetesSection[KubePod]
	Events                                   KubernetesSection[KubeEvent]
	Workloads                                []KubeWorkloadGroup
	Services                                 KubernetesSection[KubeService]
	Volumes                                  KubernetesSection[KubeVolume]
	MetricsError, EndpointError, VolumeError string
	VolumesPartial                           bool
}

type kubernetesClient struct {
	collector *Collector
	context   string
	namespace string
	slots     chan struct{}
}

func (c *Collector) inspectKubernetes(ctx context.Context, view Inspection) (Inventory, error) {
	if c.platform != "linux" && c.platform != "darwin" && c.platform != "windows" {
		return Inventory{}, ErrInspectionUnsupported
	}
	client := &kubernetesClient{collector: c, slots: make(chan struct{}, 4)}
	// Project only context identity and namespace. Kubeconfig credentials stay
	// on the target and the same context is used for each request in a sample.
	config, err := client.exec(ctx, "config", "view", "--minify", "-o", `go-template={{index . "current-context"}}{{"\n"}}{{range .contexts}}{{.context.namespace}}{{end}}`)
	if err != nil {
		return Inventory{}, err
	}
	name, namespace, _ := strings.Cut(strings.TrimRight(string(config), "\r\n"), "\n")
	client.context, client.namespace = strings.TrimSpace(name), strings.TrimSpace(namespace)
	if client.context == "" || strings.ContainsAny(client.context, "\x00\r\n") {
		return Inventory{}, errors.New("missing Kubernetes context")
	}
	if client.namespace == "" || client.namespace == "<no value>" {
		client.namespace = "default"
	}
	if !validKubeName(client.namespace) {
		return Inventory{}, errors.New("invalid Kubernetes namespace")
	}

	data := &KubernetesInventory{}
	switch view {
	case KubernetesOverview:
		kubeParallel(
			func() { data.Nodes = client.nodes(ctx) },
			func() { data.Pods = client.pods(ctx, false) },
			func() { data.Workloads = client.workloads(ctx, false) },
		)
	case KubernetesNodes:
		data.Nodes = client.nodes(ctx)
		if data.Nodes.Error == "" && len(data.Nodes.Items) > 0 {
			data.MetricsError = client.nodeMetrics(ctx, data.Nodes.Items)
		}
	case KubernetesPods:
		kubeParallel(
			func() { data.Pods = client.pods(ctx, true) },
			func() { data.Events = client.events(ctx) },
		)
		if data.Pods.Error == "" && len(data.Pods.Items) > 0 {
			data.MetricsError = client.podMetrics(ctx, data.Pods.Namespace, data.Pods.Items)
		}
	case KubernetesDeployments:
		data.Workloads = client.workloads(ctx, true)
	case KubernetesEvents:
		data.Events = client.events(ctx)
	case KubernetesServices:
		data.Services = client.services(ctx)
		if data.Services.Error == "" && len(data.Services.Items) > 0 {
			data.EndpointError = client.serviceEndpoints(ctx, &data.Services)
		}
	case KubernetesStorage:
		data.Volumes = client.volumes(ctx)
		if data.Volumes.Error == "" && len(data.Volumes.Items) > 0 {
			data.VolumesPartial, data.VolumeError = client.volumeUsage(ctx, &data.Volumes)
		}
	}
	if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
		return Inventory{}, ctx.Err()
	}
	return Inventory{Context: client.context, At: time.Now(), Kubernetes: data}, nil
}

func kubeParallel(tasks ...func()) {
	var group sync.WaitGroup
	for _, task := range tasks {
		group.Go(task)
	}
	group.Wait()
}

func (k *kubernetesClient) exec(ctx context.Context, args ...string) ([]byte, error) {
	select {
	case k.slots <- struct{}{}:
		defer func() { <-k.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if k.context != "" {
		args = append([]string{"--context", k.context, "--request-timeout=8s"}, args...)
	}
	out, err := k.collector.exec(ctx, kubernetesCommand(k.collector.platform, args))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(out) > MaxOutput {
		return nil, errors.New("Kubernetes response exceeded the output limit.")
	}
	if err == nil {
		return out, nil
	}
	if commandNotFound(err) {
		return nil, &MissingToolError{Tool: "kubectl / k3s"}
	}
	message := strings.TrimSpace(string(out))
	if message == "" {
		return nil, err
	}
	if strings.Contains(message, "Error executing template:") || strings.Contains(message, "error executing template") {
		return nil, errors.New("Invalid Kubernetes inventory response.")
	}
	runes := []rune(message)
	return nil, fmt.Errorf("%w: %s", err, string(runes[:min(320, len(runes))]))
}

func kubernetesCommand(platform string, args []string) string {
	var quoted []string
	if platform == "windows" {
		for _, arg := range args {
			quoted = append(quoted, windowsKubeArg(arg))
		}
		// Windows PowerShell's native argument parsing strips embedded double
		// quotes. Give the process an escaped Windows argument string directly.
		arguments := strings.ReplaceAll(strings.Join(quoted, " "), "'", "''")
		return PowerShell(windowsTool("kubectl", `
$info = New-Object System.Diagnostics.ProcessStartInfo
$info.FileName = $tool
$info.UseShellExecute = $false
$info.Arguments = '`+arguments+`'
$process = [System.Diagnostics.Process]::Start($info)
$process.WaitForExit()
exit $process.ExitCode`))
	}
	for _, arg := range args {
		quoted = append(quoted, "'"+strings.ReplaceAll(arg, "'", "'\"'\"'")+"'")
	}
	arguments := strings.Join(quoted, " ")
	return "export LC_ALL=C\n" +
		"if command -v kubectl >/dev/null 2>&1; then exec kubectl " + arguments + "\n" +
		"elif command -v k3s >/dev/null 2>&1; then exec k3s kubectl " + arguments + "\nfi\nexit 127"
}

func windowsKubeArg(arg string) string {
	var quoted strings.Builder
	quoted.WriteByte('"')
	slashes := 0
	for _, c := range arg {
		if c == '\\' {
			slashes++
			continue
		}
		if c == '"' {
			quoted.WriteString(strings.Repeat(`\`, slashes+1))
		}
		quoted.WriteString(strings.Repeat(`\`, slashes))
		quoted.WriteRune(c)
		slashes = 0
	}
	quoted.WriteString(strings.Repeat(`\`, slashes*2))
	quoted.WriteByte('"')
	return quoted.String()
}

func kubeForbidden(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "forbidden")
}

// list uses a fixed client-side projection, so workload specs, annotations,
// secrets and environment variables never cross the SSH connection.
func (k *kubernetesClient) list(ctx context.Context, resource, projection, scope string, flags ...string) ([][]string, bool, error) {
	templates := kubeFields
	if strings.Contains(projection, `{{template "status"`) {
		templates += kubeContainerStatus
	}
	const marker = `{{template "f" "item"}}{{template "f" $i}}{{"\n"}}`
	format := templates + `{{range $i, $item := .items}}{{if le $i 500}}` + marker + projection + `{{end}}{{end}}`
	if resource == "events" {
		// kubectl sorts by creation time, oldest first. Send only the last
		// 500 and flag the truncated view before the first event.
		format = templates + `{{with .items}}{{if gt (len .) 500}}{{template "f" "item"}}{{template "f" "tail"}}{{"\n"}}{{end}}` +
			`{{range $i, $item := .}}{{if le (len (slice $.items $i)) 500}}` + projection + `{{end}}{{end}}{{end}}`
	}
	args := []string{"get", resource, "-o", "go-template=" + format}
	if scope == "*" {
		args = append(args, "--all-namespaces")
	} else if scope != "" {
		args = append(args, "--namespace", scope)
	}
	out, err := k.exec(ctx, append(args, flags...)...)
	if err != nil {
		return nil, false, err
	}
	var rows [][]string
	limited := false
	for line := range strings.Lines(string(out)) {
		fields := strings.Split(strings.TrimRight(line, "\r\n\t"), "\t")
		for i, field := range fields {
			fields[i], err = strconv.Unquote(field)
			if err != nil {
				return nil, false, errors.New("invalid Kubernetes inventory response")
			}
		}
		if fields[0] == "item" {
			// A template emits a marker before each resource. Keep
			// a whole resource and its child rows together at the limit.
			if len(fields) != 2 {
				return nil, false, errors.New("invalid Kubernetes inventory response")
			}
			if fields[1] == "tail" {
				limited = true
			}
			if fields[1] == "500" {
				limited = true
				break
			}
			continue
		}
		rows = append(rows, fields)
	}
	return rows, limited, nil
}

func kubeList[T any](ctx context.Context, k *kubernetesClient, resource, projection string, namespaced bool,
	parse func([][]string) []T, flags ...string) KubernetesSection[T] {
	scope := ""
	if namespaced {
		scope = "*"
	}
	rows, limited, err := k.list(ctx, resource, projection, scope, flags...)
	if scope == "*" && kubeForbidden(err) {
		scope = k.namespace
		rows, limited, err = k.list(ctx, resource, projection, scope, flags...)
	}
	if err != nil {
		return KubernetesSection[T]{Error: err.Error()}
	}
	return KubernetesSection[T]{Items: parse(rows), Namespace: strings.Trim(scope, "*"), Limited: limited}
}

func validKubeName(name string) bool {
	if len(name) == 0 || len(name) > 253 {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}
