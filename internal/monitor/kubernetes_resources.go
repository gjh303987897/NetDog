package monitor

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Project typed data as quoted fields. Event messages can contain tabs, quotes
// and newlines, so each field is escaped before crossing the transport.
const kubeFields = `{{define "f"}}{{if eq (printf "%v" .) "<nil>"}}{{printf "%q" ""}}{{else}}{{printf "%q" (printf "%v" .)}}{{end}}{{"\t"}}{{end}}`

const kubeNodeFields = `{{template "f" "node"}}{{template "f" .metadata.name}}{{template "f" .status.nodeInfo.kubeletVersion}}{{template "f" .status.allocatable.cpu}}{{template "f" .status.allocatable.memory}}{{"\n"}}` +
	`{{range .status.conditions}}{{template "f" "condition"}}{{template "f" .type}}{{template "f" .status}}{{template "f" .reason}}{{template "f" .message}}{{"\n"}}{{end}}`

const kubePodFields = `{{template "f" "pod"}}{{template "f" .metadata.namespace}}{{template "f" .metadata.name}}{{template "f" .metadata.uid}}{{template "f" .spec.nodeName}}{{template "f" .status.phase}}{{template "f" .status.reason}}{{template "f" .metadata.deletionTimestamp}}{{template "f" .metadata.creationTimestamp}}{{"\n"}}` +
	`{{range .status.conditions}}{{template "f" "condition"}}{{template "f" .type}}{{template "f" .status}}{{template "f" .reason}}{{template "f" .message}}{{"\n"}}{{end}}` +
	`{{range .spec.containers}}{{template "f" "container"}}{{template "f" .name}}{{template "f" .resources.requests.cpu}}{{template "f" .resources.requests.memory}}{{template "f" .resources.limits.cpu}}{{template "f" .resources.limits.memory}}{{"\n"}}{{end}}` +
	`{{range .spec.initContainers}}{{template "f" "init"}}{{template "f" .name}}{{template "f" .resources.requests.cpu}}{{template "f" .resources.requests.memory}}{{template "f" .resources.limits.cpu}}{{template "f" .resources.limits.memory}}{{"\n"}}{{end}}` +
	`{{range .status.containerStatuses}}{{template "status" .}}{{end}}{{range .status.initContainerStatuses}}{{template "status" .}}{{end}}`

const kubeContainerStatus = `{{define "status"}}{{template "f" "status"}}{{template "f" .name}}{{template "f" .ready}}{{template "f" .restartCount}}{{template "f" .state.waiting.reason}}{{template "f" .state.terminated.reason}}{{template "f" .state.terminated.exitCode}}{{template "f" .lastState.terminated.reason}}{{template "f" .lastState.terminated.exitCode}}{{"\n"}}{{end}}`

const kubeEventFields = `{{template "f" .metadata.namespace}}{{template "f" .involvedObject.kind}}{{template "f" .involvedObject.name}}{{template "f" .involvedObject.uid}}{{template "f" .reason}}{{template "f" .message}}{{template "f" .series.count}}{{template "f" .count}}{{template "f" .series.lastObservedTime}}{{template "f" .lastTimestamp}}{{template "f" .eventTime}}{{template "f" .metadata.creationTimestamp}}{{"\n"}}`

const kubeServiceFields = `{{template "f" .metadata.namespace}}{{template "f" .metadata.name}}{{template "f" .spec.type}}{{template "f" .spec.clusterIP}}{{template "f" .spec.externalName}}{{range .spec.ports}}{{template "f" (printf "%v/%v" .port .protocol)}}{{end}}{{"\n"}}`

const kubeEndpointFields = `{{$slice := .}}{{with .metadata.labels}}{{with index . "kubernetes.io/service-name"}}{{$service := .}}` +
	`{{range $slice.endpoints}}{{$endpoint := .}}{{range .addresses}}{{template "f" $slice.metadata.namespace}}{{template "f" $service}}{{template "f" .}}{{template "f" $endpoint.targetRef.uid}}{{template "f" $endpoint.conditions.ready}}{{template "f" $endpoint.conditions.terminating}}{{"\n"}}{{end}}{{end}}{{end}}{{end}}`

const kubeVolumeFields = `{{template "f" .metadata.namespace}}{{template "f" .metadata.name}}{{template "f" .status.phase}}{{template "f" .spec.storageClassName}}{{template "f" .spec.volumeName}}{{template "f" .spec.resources.requests.storage}}{{template "f" .status.capacity.storage}}{{"\n"}}`

const kubeVolumeMountFields = `{{$ns := .metadata.namespace}}{{$node := .spec.nodeName}}{{range .spec.volumes}}{{with .persistentVolumeClaim}}{{template "f" $ns}}{{template "f" .claimName}}{{template "f" $node}}{{"\n"}}{{end}}{{end}}`

type KubeResource struct{ CPU, Memory float64 } // CPU cores and memory bytes

type KubeSample struct {
	Usage KubeResource
	At    time.Time
}

type KubeCondition struct{ Type, Status, Reason, Message string }

type KubeNode struct {
	Name, Version string
	Allocatable   KubeResource
	Conditions    []KubeCondition
	Sample        *KubeSample
}

func (n KubeNode) Ready() bool { return kubeConditionIs(n.Conditions, "Ready", "True") }
func (n KubeNode) Pressured() bool {
	return kubeConditionIs(n.Conditions, "MemoryPressure", "True") || kubeConditionIs(n.Conditions, "DiskPressure", "True") || kubeConditionIs(n.Conditions, "PIDPressure", "True")
}

func kubeConditionIs(conditions []KubeCondition, kind, status string) bool {
	return slices.ContainsFunc(conditions, func(c KubeCondition) bool { return c.Type == kind && c.Status == status })
}

type KubePod struct {
	Namespace, Name, UID, Node, Phase, Reason string
	Created                                   time.Time
	Terminating                               bool
	Conditions                                []KubeCondition
	Containers                                []KubeContainer
}

func (p KubePod) Unhealthy() bool {
	return !p.Terminating && p.Phase != "Succeeded" && !kubeConditionIs(p.Conditions, "Ready", "True")
}

func (p KubePod) Restarts() int {
	count := 0
	for _, c := range p.Containers {
		count += c.Restarts
	}
	return count
}

func (p KubePod) Status() string {
	if p.Terminating {
		return "Terminating"
	}
	if p.Reason != "" {
		return p.Reason
	}
	for _, c := range p.Containers {
		if c.State != "" && c.State != "Completed" {
			return c.State
		}
	}
	return p.Phase
}

// TotalUsage is present only when each regular container had a sample. Any
// reported init container usage is included, including native sidecars.
func (p KubePod) TotalUsage() *KubeSample {
	var total KubeSample
	for _, c := range p.Containers {
		if c.Sample == nil {
			if !c.Init {
				return nil
			}
			continue
		}
		total.Usage.CPU += c.Sample.Usage.CPU
		total.Usage.Memory += c.Sample.Usage.Memory
		total.At = c.Sample.At
	}
	if total.At.IsZero() {
		return nil
	}
	return &total
}

type KubeContainer struct {
	Name, State, ExitCode, LastExit, LastExitCode string
	Ready, Init                                   bool
	Restarts                                      int
	Requests, Limits                              KubeResource
	Sample                                        *KubeSample
}

type KubeEvent struct {
	Namespace, Kind, Object, UID, Reason, Message string
	Count                                         int
	At                                            time.Time
}

type KubeWorkloadGroup struct {
	Kind string
	KubernetesSection[KubeWorkload]
}

type KubeWorkload struct {
	Namespace, Name, Condition, Target string
	Desired, Current, Ready, Failed    int
	MinReplicas, MaxReplicas           int
}

type KubeService struct {
	Namespace, Name, Type, IP, ExternalName, Ports string
	Backends, Ready                                int
	HasEndpoints                                   bool
}

type KubeVolume struct {
	Namespace, Name, Phase, Class, Volume string
	Requested, Capacity                   float64
	Usage                                 *KubeVolumeUsage
}

type KubeVolumeUsage struct {
	Used, Capacity uint64
	At             time.Time
}

func kubeTime(values ...string) time.Time {
	for _, input := range values {
		if parsed, err := time.Parse(time.RFC3339Nano, input); err == nil {
			return parsed
		}
	}
	return time.Time{}
}

func kubeInt(value string) int {
	n, _ := strconv.ParseInt(value, 10, 32)
	return int(n)
}

func parseKubeNodes(rows [][]string) []KubeNode {
	var nodes []KubeNode
	for _, row := range rows {
		switch row[0] {
		case "node":
			if len(row) == 5 {
				nodes = append(nodes, KubeNode{Name: row[1], Version: row[2], Allocatable: kubeResource(row[3], row[4])})
			}
		case "condition":
			if len(row) == 5 && len(nodes) > 0 {
				node := &nodes[len(nodes)-1]
				node.Conditions = append(node.Conditions, KubeCondition{row[1], row[2], row[3], row[4]})
			}
		}
	}
	return nodes
}

func parseKubePods(rows [][]string) []KubePod {
	var pods []KubePod
	for _, row := range rows {
		if row[0] == "pod" && len(row) == 9 {
			pods = append(pods, KubePod{Namespace: row[1], Name: row[2], UID: row[3], Node: row[4], Phase: row[5],
				Reason: row[6], Terminating: row[7] != "", Created: kubeTime(row[8])})
			continue
		}
		if len(pods) == 0 {
			continue
		}
		pod := &pods[len(pods)-1]
		switch row[0] {
		case "condition":
			if len(row) == 5 {
				pod.Conditions = append(pod.Conditions, KubeCondition{row[1], row[2], row[3], row[4]})
			}
		case "container", "init":
			if len(row) == 6 {
				pod.Containers = append(pod.Containers, KubeContainer{Name: row[1], Init: row[0] == "init",
					Requests: kubeResource(row[2], row[3]), Limits: kubeResource(row[4], row[5])})
			}
		case "status":
			if len(row) != 9 {
				continue
			}
			i := slices.IndexFunc(pod.Containers, func(c KubeContainer) bool { return c.Name == row[1] })
			if i >= 0 {
				c := &pod.Containers[i]
				c.Ready, c.Restarts = row[2] == "true", kubeInt(row[3])
				c.State, c.ExitCode, c.LastExit, c.LastExitCode = row[4], row[6], row[7], row[8]
				if c.State == "" {
					c.State = row[5]
				}
			}
		}
	}
	return pods
}

func (k *kubernetesClient) nodes(ctx context.Context) KubernetesSection[KubeNode] {
	return kubeList(ctx, k, "nodes", kubeNodeFields, false, parseKubeNodes)
}

func (k *kubernetesClient) pods(ctx context.Context, details bool) KubernetesSection[KubePod] {
	fields := kubePodFields
	if !details {
		// Health uses only Pod conditions and phase.
		fields, _, _ = strings.Cut(fields, `{{range .spec.containers}}`)
	}
	return kubeList(ctx, k, "pods", fields, true, parseKubePods)
}

func (k *kubernetesClient) events(ctx context.Context) KubernetesSection[KubeEvent] {
	return kubeList(ctx, k, "events", kubeEventFields, true, func(rows [][]string) []KubeEvent {
		var events []KubeEvent
		for _, row := range rows {
			if len(row) == 12 {
				events = append(events, KubeEvent{row[0], row[1], row[2], row[3], row[4], row[5],
					max(1, kubeInt(row[6]), kubeInt(row[7])), kubeTime(row[8:12]...)})
			}
		}
		slices.SortStableFunc(events, func(a, b KubeEvent) int { return b.At.Compare(a.At) })
		return events
	}, "--field-selector=type=Warning", "--sort-by=.metadata.creationTimestamp")
}

func (k *kubernetesClient) workloads(ctx context.Context, extended bool) []KubeWorkloadGroup {
	kinds := []struct {
		kind, resource, desired, current, ready, failed, condition string
	}{
		{"Deployment", "deployments", ".spec.replicas", ".status.replicas", ".status.availableReplicas", "", ""},
		{"StatefulSet", "statefulsets", ".spec.replicas", ".status.replicas", ".status.readyReplicas", "", ""},
		{"DaemonSet", "daemonsets", ".status.desiredNumberScheduled", ".status.currentNumberScheduled", ".status.numberReady", "", ""},
		{"Job", "jobs", ".spec.completions", ".status.active", ".status.succeeded", ".status.failed", `{{range .status.conditions}}{{if and (or (eq .type "Failed") (eq .type "Complete")) (eq .status "True")}}{{template "f" .type}}{{end}}{{end}}`},
		{"HPA", "horizontalpodautoscalers.v2.autoscaling", ".status.desiredReplicas", ".status.currentReplicas", "", "", kubeHPAFields},
	}
	if !extended {
		kinds = kinds[:3]
	}
	out := make([]KubeWorkloadGroup, len(kinds))
	var tasks []func()
	for i, spec := range kinds {
		tasks = append(tasks, func() {
			fields := `{{template "f" .metadata.namespace}}{{template "f" .metadata.name}}`
			for _, field := range []string{spec.desired, spec.current, spec.ready, spec.failed} {
				if field == "" {
					field = `""`
				}
				fields += `{{template "f" ` + field + `}}`
			}
			fields += spec.condition + `{{"\n"}}`
			section := kubeList(ctx, k, spec.resource, fields, true, func(rows [][]string) []KubeWorkload {
				var workloads []KubeWorkload
				for _, row := range rows {
					if len(row) < 6 {
						continue
					}
					work := KubeWorkload{Namespace: row[0], Name: row[1], Desired: kubeInt(row[2]),
						Current: kubeInt(row[3]), Ready: kubeInt(row[4]), Failed: kubeInt(row[5])}
					flags := row[6:]
					if spec.kind == "Job" && row[2] == "" {
						work.Desired = 1
					}
					if spec.kind == "HPA" && len(row) >= 10 {
						work.MinReplicas, work.MaxReplicas = kubeInt(row[6]), kubeInt(row[7])
						work.Target = row[8] + "/" + row[9]
						flags = row[10:]
					}
					work.Condition = strings.Join(flags, " · ")
					workloads = append(workloads, work)
				}
				return workloads
			})
			out[i] = KubeWorkloadGroup{spec.kind, section}
		})
	}
	kubeParallel(tasks...)
	return out
}

const kubeHPAFields = `{{template "f" .spec.minReplicas}}{{template "f" .spec.maxReplicas}}{{template "f" .spec.scaleTargetRef.kind}}{{template "f" .spec.scaleTargetRef.name}}` +
	`{{range .status.conditions}}{{if or (and (eq .type "ScalingLimited") (eq .status "True")) (and (or (eq .type "AbleToScale") (eq .type "ScalingActive")) (eq .status "False"))}}{{template "f" .reason}}{{end}}{{end}}`

func (k *kubernetesClient) services(ctx context.Context) KubernetesSection[KubeService] {
	return kubeList(ctx, k, "services", kubeServiceFields, true, func(rows [][]string) []KubeService {
		var services []KubeService
		for _, row := range rows {
			if len(row) >= 5 {
				services = append(services, KubeService{Namespace: row[0], Name: row[1], Type: row[2], IP: row[3], ExternalName: row[4], Ports: strings.Join(row[5:], " · ")})
			}
		}
		return services
	})
}

func kubeScope(namespace string) string {
	if namespace == "" {
		return "*"
	}
	return namespace
}

func (k *kubernetesClient) serviceEndpoints(ctx context.Context, services *KubernetesSection[KubeService]) string {
	rows, limited, err := k.list(ctx, "endpointslices.discovery.k8s.io", kubeEndpointFields, kubeScope(services.Namespace))
	if err != nil {
		return err.Error()
	}
	if limited {
		return "Endpoint counts unavailable because the response was incomplete."
	}
	endpoints := make(map[string]map[string]bool)
	for _, row := range rows {
		if len(row) != 6 || row[1] == "" {
			continue
		}
		service := row[0] + "/" + row[1]
		identity := row[3]
		if identity == "" {
			identity = row[2]
		}
		if endpoints[service] == nil {
			endpoints[service] = make(map[string]bool)
		}
		endpoints[service][identity] = endpoints[service][identity] || (row[4] != "false" && row[5] != "true")
	}
	for i := range services.Items {
		service := &services.Items[i]
		if service.Type == "ExternalName" {
			continue
		}
		ready := endpoints[service.Namespace+"/"+service.Name]
		service.HasEndpoints, service.Backends = true, len(ready)
		for _, value := range ready {
			if value {
				service.Ready++
			}
		}
	}
	return ""
}

func (k *kubernetesClient) volumes(ctx context.Context) KubernetesSection[KubeVolume] {
	return kubeList(ctx, k, "persistentvolumeclaims", kubeVolumeFields, true, func(rows [][]string) []KubeVolume {
		var volumes []KubeVolume
		for _, row := range rows {
			if len(row) == 7 {
				volumes = append(volumes, KubeVolume{Namespace: row[0], Name: row[1], Phase: row[2], Class: row[3], Volume: row[4], Requested: kubeQuantity(row[5]), Capacity: kubeQuantity(row[6])})
			}
		}
		return volumes
	})
}
