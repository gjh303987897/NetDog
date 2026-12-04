package monitor

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Convert Kubernetes resource quantities to cores or bytes. Kubernetes uses
// either decimal SI, binary SI, or exponent notation for both resources.
func kubeQuantity(raw string) float64 {
	for _, unit := range []struct {
		suffix string
		factor float64
	}{
		{"Ki", 1 << 10}, {"Mi", 1 << 20}, {"Gi", 1 << 30}, {"Ti", 1 << 40}, {"Pi", 1 << 50}, {"Ei", 1 << 60},
		{"n", 1e-9}, {"u", 1e-6}, {"m", 1e-3}, {"k", 1e3}, {"M", 1e6}, {"G", 1e9}, {"T", 1e12}, {"P", 1e15}, {"E", 1e18}, {"", 1},
	} {
		if number, ok := strings.CutSuffix(raw, unit.suffix); ok {
			value, err := strconv.ParseFloat(number, 64)
			value *= unit.factor
			if err == nil && value >= 0 && !math.IsInf(value, 0) && value <= math.MaxInt64 {
				return value
			}
			return 0
		}
	}
	return 0
}

func kubeResource(cpu, memory string) KubeResource {
	return KubeResource{CPU: kubeQuantity(cpu), Memory: kubeQuantity(memory)}
}

type kubeIdentity struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

type kubeMetricList struct {
	Items []struct {
		Metadata   kubeIdentity      `json:"metadata"`
		Timestamp  time.Time         `json:"timestamp"`
		Usage      map[string]string `json:"usage"`
		Containers []struct {
			Name  string            `json:"name"`
			Usage map[string]string `json:"usage"`
		} `json:"containers"`
	} `json:"items"`
}

func (k *kubernetesClient) metrics(ctx context.Context, path string) (kubeMetricList, string) {
	var list kubeMetricList
	const base = "/apis/metrics.k8s.io/"
	raw, err := k.exec(ctx, "get", "--raw", base+"v1beta1"+path)
	if err != nil && strings.Contains(err.Error(), "(NotFound)") {
		raw, err = k.exec(ctx, "get", "--raw", base+"v1"+path)
	}
	if err != nil {
		return list, err.Error()
	}
	if err := json.Unmarshal(raw, &list); err != nil || list.Items == nil {
		return list, "Invalid response from the Kubernetes Metrics API."
	}
	return list, ""
}

func (k *kubernetesClient) nodeMetrics(ctx context.Context, nodes []KubeNode) string {
	list, issue := k.metrics(ctx, "/nodes")
	if issue != "" {
		return issue
	}
	byName := make(map[string]KubeSample)
	for _, item := range list.Items {
		if !item.Timestamp.IsZero() && item.Usage["cpu"] != "" && item.Usage["memory"] != "" {
			byName[item.Metadata.Name] = KubeSample{kubeResource(item.Usage["cpu"], item.Usage["memory"]), item.Timestamp}
		}
	}
	for i := range nodes {
		if sample, ok := byName[nodes[i].Name]; ok {
			nodes[i].Sample = &sample
		}
	}
	return ""
}

func (k *kubernetesClient) podMetrics(ctx context.Context, namespace string, pods []KubePod) string {
	path := ""
	if namespace != "" {
		path += "/namespaces/" + namespace
	}
	list, issue := k.metrics(ctx, path+"/pods")
	if issue != "" {
		return issue
	}
	byName := make(map[kubeIdentity]int, len(pods))
	for i, pod := range pods {
		byName[kubeIdentity{pod.Namespace, pod.Name}] = i
	}
	for _, item := range list.Items {
		idx, ok := byName[item.Metadata]
		if !ok || item.Timestamp.IsZero() || item.Timestamp.Before(pods[idx].Created) {
			continue
		}
		pod := &pods[idx]
		for _, container := range item.Containers {
			if container.Usage["cpu"] == "" || container.Usage["memory"] == "" {
				continue
			}
			if i := slices.IndexFunc(pod.Containers, func(c KubeContainer) bool { return c.Name == container.Name }); i >= 0 {
				pod.Containers[i].Sample = &KubeSample{kubeResource(container.Usage["cpu"], container.Usage["memory"]), item.Timestamp}
			}
		}
	}
	return ""
}

// Only sample nodes known to mount a visible bound claim. The existing
// Kubernetes identity must already be allowed to read the kubelet Summary API.
func (k *kubernetesClient) volumeUsage(ctx context.Context, volumes *KubernetesSection[KubeVolume]) (bool, string) {
	claims := make(map[kubeIdentity]int)
	for i, volume := range volumes.Items {
		if volume.Phase == "Bound" {
			claims[kubeIdentity{volume.Namespace, volume.Name}] = i
		}
	}
	if len(claims) == 0 {
		return false, ""
	}
	rows, limited, err := k.list(ctx, "pods", kubeVolumeMountFields, kubeScope(volumes.Namespace))
	if err != nil {
		return false, err.Error()
	}
	var names []string
	relevant := make(map[string]map[kubeIdentity]struct{})
	for _, row := range rows {
		if len(row) != 3 || !validKubeName(row[2]) {
			continue
		}
		identity := kubeIdentity{row[0], row[1]}
		if _, ok := claims[identity]; ok {
			if relevant[row[2]] == nil {
				names = append(names, row[2])
				relevant[row[2]] = make(map[kubeIdentity]struct{})
			}
			relevant[row[2]][identity] = struct{}{}
		}
	}
	// Prefer nodes covering more distinct claims when not all nodes fit.
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(relevant[b]), len(relevant[a])), cmp.Compare(a, b))
	})
	const maxVolumeNodes = 8
	if len(names) > maxVolumeNodes {
		names, limited = names[:maxVolumeNodes], true
	}
	type response struct {
		metrics map[kubeIdentity]KubeVolumeUsage
		issue   string
	}
	results := make([]response, len(names))
	var tasks []func()
	for i, node := range names {
		tasks = append(tasks, func() {
			raw, err := k.exec(ctx, "get", "--raw", "/api/v1/nodes/"+node+"/proxy/stats/summary")
			if err != nil {
				results[i].issue = err.Error()
				return
			}
			results[i].metrics, err = kubeVolumeSamples(raw)
			if err != nil {
				results[i].issue = "Invalid response from the kubelet Summary API."
			}
		})
	}
	kubeParallel(tasks...)
	issue := ""
	for _, result := range results {
		if result.issue != "" {
			limited, issue = true, result.issue
		}
		for identity, sample := range result.metrics {
			if i, ok := claims[identity]; ok {
				volume := &volumes.Items[i]
				// A shared claim may appear under multiple pods or nodes.
				if volume.Usage == nil || sample.At.After(volume.Usage.At) {
					volume.Usage = &sample
				}
			}
		}
	}
	return limited, issue
}

func kubeVolumeSamples(raw []byte) (map[kubeIdentity]KubeVolumeUsage, error) {
	var summary struct {
		Pods []struct {
			Volume []struct {
				Claim    *kubeIdentity `json:"pvcRef"`
				Time     time.Time     `json:"time"`
				Used     *uint64       `json:"usedBytes"`
				Capacity uint64        `json:"capacityBytes"`
			} `json:"volume"`
		} `json:"pods"`
	}
	if err := json.Unmarshal(raw, &summary); err != nil {
		return nil, err
	}
	samples := make(map[kubeIdentity]KubeVolumeUsage)
	for _, pod := range summary.Pods {
		for _, volume := range pod.Volume {
			if volume.Claim == nil || volume.Used == nil || volume.Capacity == 0 {
				continue
			}
			if old, ok := samples[*volume.Claim]; !ok || volume.Time.After(old.At) {
				samples[*volume.Claim] = KubeVolumeUsage{*volume.Used, volume.Capacity, volume.Time}
			}
		}
	}
	return samples, nil
}
