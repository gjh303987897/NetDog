package app

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/monitor"
)

const kubernetesRefreshInterval = 20 * time.Second

func (a *App) kubernetesView(c *ui.Context, id string, state monitorState) {
	// The picker can start or switch requests earlier in this same frame.
	latest := a.monitorData[id]
	if latest.InventoryKind == state.InventoryKind && !latest.InventoryBusy && !latest.KubeRefreshAt.IsZero() && a.monitorRuns[id] != nil {
		if delay := latest.KubeRefreshAt.Sub(c.Now()); delay <= 0 {
			a.monitorInventory(id, state.InventoryKind)
		} else {
			c.After(delay)
		}
	}
	if state.InventoryBusy && state.Inventory.Kubernetes == nil {
		ui.Spinner(c).Label(a.T("Collecting system inventory…"))
	}
	if state.InventoryError != "" {
		a.kubeIssue(c, "Could not load Kubernetes inventory", state.InventoryError)
	}
	data := state.Inventory.Kubernetes
	if data == nil {
		return
	}
	timeLabel := "Updated at %s"
	if state.InventoryError != "" {
		timeLabel = "Last successful sample: %s"
	}
	ui.Column(c.Key("cluster-context")).FillWidth().Gap(3).Children(func() {
		ui.Text(c, a.T("Kubernetes context: %s", state.Inventory.Context)).FontSize(12).Bold().Selectable()
		a.kubeCaption(c, a.T(timeLabel, state.Inventory.At.Local().Format("15:04:05")))
	})
	if state.InventoryKind == monitor.KubernetesOverview {
		a.kubernetesOverview(c, id, data)
		return
	}
	search := state.InventorySearch
	label := a.T("Filter entries")
	if ui.TextInput(c.Key([2]string{"kube-search", string(state.InventoryKind)}), &search).Label(label).Placeholder(label).FillWidth().Height(40).Changed() {
		latest := a.monitorData[id]
		latest.InventorySearch = search
		a.monitorData[id] = latest
	}
	issues := state.KubeIssuesOnly
	filter := "Show issues only"
	if state.KubePressure {
		filter = "Show pressured nodes only"
	}
	if state.InventoryKind != monitor.KubernetesEvents && ui.Checkbox(c, &issues, a.T(filter)).Changed() {
		latest := a.monitorData[id]
		latest.KubeIssuesOnly = issues
		a.monitorData[id] = latest
	}
	query := strings.Fields(strings.ToLower(search))
	listKey := struct {
		Kind   monitor.Inspection
		Query  string
		Issues bool
	}{state.InventoryKind, search, issues}
	list := ui.Column(c.Key(listKey)).FillWidth().Gap(8)
	limit := ui.Local(list, "limit", func() int { return 20 })
	list.Children(func() {
		shown := 0
		available := false
		visit := func(abnormal bool, draw func(), fields ...string) {
			if issues && !abnormal || !kubeMatches(query, fields...) {
				return
			}
			shown++
			if shown <= *limit {
				draw()
			}
		}
		switch state.InventoryKind {
		case monitor.KubernetesNodes:
			available = data.Nodes.Error == ""
			a.kubeSectionInfo(c, "Nodes", data.Nodes.Namespace, data.Nodes.Error, data.Nodes.Limited)
			a.kubeIssue(c, "CPU and memory samples unavailable", data.MetricsError)
			nodes := kubeSort(c, a, data.Nodes.Items, func(n monitor.KubeNode) *monitor.KubeSample { return n.Sample }, nil)
			for _, node := range nodes {
				fields := []string{node.Name, node.Version}
				for _, condition := range node.Conditions {
					fields = append(fields, condition.Type, condition.Reason)
				}
				abnormal := node.Pressured() || (!state.KubePressure && !node.Ready())
				visit(abnormal, func() { a.kubeNodeCard(c.Key([1]string{node.Name}), id, node) }, fields...)
			}
		case monitor.KubernetesPods:
			available = data.Pods.Error == ""
			a.kubeSectionInfo(c, "Pods", data.Pods.Namespace, data.Pods.Error, data.Pods.Limited)
			a.kubeIssue(c, "CPU and memory samples unavailable", data.MetricsError)
			pods := kubeSort(c, a, data.Pods.Items, monitor.KubePod.TotalUsage, monitor.KubePod.Restarts)
			for _, pod := range pods {
				visit(pod.Unhealthy(), func() { a.kubePodCard(c.Key([2]string{pod.Namespace, pod.Name}), id, pod, data.Events) },
					pod.Namespace, pod.Name, pod.Node, pod.Status())
			}
		case monitor.KubernetesEvents:
			available = data.Events.Error == ""
			a.kubeSectionInfo(c, "Warning events", data.Events.Namespace, data.Events.Error, data.Events.Limited)
			for i, event := range data.Events.Items {
				visit(true, func() { a.kubeCard(c.Key(i)).Children(func() { a.kubeEvent(c, event, true) }) },
					event.Namespace, event.Object, event.Kind, event.Reason, event.Message)
			}
		case monitor.KubernetesDeployments:
			kindPicker := ui.Box(c.Key("workload-kind")).FillWidth()
			kind := ui.Local(kindPicker, "choice", func() string { return "" })
			kindPicker.Children(func() {
				options := []string{""}
				labels := []string{"All workload types"}
				for _, group := range data.Workloads {
					options, labels = append(options, group.Kind), append(labels, group.Kind)
				}
				if a.selectValue(c, kind, options, labels, "Workload type").FillWidth().Height(36).Changed() {
					*limit = 20
				}
			})
			if len(data.Workloads) == 0 {
				a.kubeCaption(c, a.T("No information available"))
			}
			for _, group := range data.Workloads {
				if *kind != "" && *kind != group.Kind {
					continue
				}
				section := c.Key(group.Kind)
				ui.Column(section).FillWidth().MinWidth(0).Gap(6).Children(func() {
					ui.Text(section, a.T(group.Kind)).FontSize(13).Bold()
					a.kubeSectionInfo(section, group.Kind, group.Namespace, group.Error, group.Limited)
					before := shown
					for _, workload := range group.Items {
						visit(kubeWorkloadIssue(group.Kind, workload),
							func() {
								a.kubeWorkloadCard(section.Key([2]string{workload.Namespace, workload.Name}), group.Kind, workload)
							},
							group.Kind, workload.Namespace, workload.Name, workload.Condition)
					}
					if shown == before && group.Error == "" {
						a.kubeCaption(section, a.T("No information available"))
					}
				})
			}
		case monitor.KubernetesServices:
			available = data.Services.Error == ""
			a.kubeSectionInfo(c, "Kubernetes services", data.Services.Namespace, data.Services.Error, data.Services.Limited)
			a.kubeIssue(c, "Endpoint counts unavailable", data.EndpointError)
			for _, service := range data.Services.Items {
				visit(service.HasEndpoints && service.Ready == 0, func() { a.kubeServiceCard(c.Key([2]string{service.Namespace, service.Name}), service) },
					service.Namespace, service.Name, service.Type, service.IP, service.ExternalName, service.Ports)
			}
		case monitor.KubernetesStorage:
			available = data.Volumes.Error == ""
			a.kubeSectionInfo(c, "Persistent storage", data.Volumes.Namespace, data.Volumes.Error, data.Volumes.Limited)
			a.kubeIssue(c, "Volume usage unavailable on some nodes", data.VolumeError)
			if data.VolumesPartial {
				a.kubeCaption(c, a.T("Some volume samples are unavailable."))
			}
			for _, volume := range data.Volumes.Items {
				full := volume.Usage != nil && float64(volume.Usage.Used)/float64(volume.Usage.Capacity) >= 0.9
				visit(volume.Phase != "Bound" || full, func() { a.kubeVolumeCard(c.Key([2]string{volume.Namespace, volume.Name}), volume) },
					volume.Namespace, volume.Name, volume.Phase, volume.Class, volume.Volume)
			}
		}
		if shown > *limit {
			if ui.Button(c, a.T("Show more (%d remaining)", shown-*limit)).MinHeight(38).Clicked() {
				*limit += 20
				c.Invalidate()
			}
		} else if shown == 0 && available {
			a.kubeCaption(c, a.T("No matching entries."))
		}
	})
}

func kubeMatches(query []string, fields ...string) bool {
	text := strings.ToLower(strings.Join(fields, " "))
	for _, word := range query {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

func kubeSort[T any](c *ui.Context, a *App, items []T, sample func(T) *monitor.KubeSample, restarts func(T) int) []T {
	anchor := ui.Box(c.Key("sort-anchor")).FillWidth()
	order := ui.Local(anchor, "order", func() string { return "default" })
	anchor.Children(func() {
		options := []string{"default", "cpu", "memory"}
		labels := []string{"Default order", "CPU usage", "Memory usage"}
		if restarts != nil {
			options, labels = append(options, "restarts"), append(labels, "Restarts")
		}
		a.selectValue(c, order, options, labels, "Sort by").FillWidth().Height(36)
	})
	if *order == "default" {
		return items
	}
	value := func(item T) float64 {
		if *order == "restarts" {
			return float64(restarts(item))
		}
		if s := sample(item); s != nil {
			if *order == "cpu" {
				return s.Usage.CPU
			}
			return s.Usage.Memory
		}
		return -1
	}
	sorted := slices.Clone(items)
	slices.SortStableFunc(sorted, func(a, b T) int { return cmp.Compare(value(b), value(a)) })
	return sorted
}

func (a *App) kubernetesOverview(c *ui.Context, id string, data *monitor.KubernetesInventory) {
	nodes, pods := data.Nodes, data.Pods
	ready, pressured, unhealthy := 0, 0, 0
	for _, node := range nodes.Items {
		if node.Ready() {
			ready++
		}
		if node.Pressured() {
			pressured++
		}
	}
	for _, pod := range pods.Items {
		if pod.Unhealthy() {
			unhealthy++
		}
	}
	workloads, shortfall := 0, 0
	for _, group := range data.Workloads {
		workloads += len(group.Items)
		for _, item := range group.Items {
			if kubeWorkloadIssue(group.Kind, item) {
				shortfall++
			}
		}
	}
	open := func(kind monitor.Inspection, issues, pressure bool) {
		a.monitorInventory(id, kind)
		latest := a.monitorData[id]
		latest.KubeIssuesOnly = issues
		latest.KubePressure = pressure
		a.monitorData[id] = latest
		c.Invalidate()
	}
	ui.Row(c.Key("health")).FillWidth().Wrap().Gap(8).Children(func() {
		a.kubeSummary(c.Key("nodes"), "Nodes ready", ready, len(nodes.Items), nodes.Error == "", ready < len(nodes.Items), func() { open(monitor.KubernetesNodes, false, false) })
		a.kubeSummary(c.Key("pressure"), "Nodes under pressure", pressured, len(nodes.Items), nodes.Error == "", pressured > 0, func() { open(monitor.KubernetesNodes, true, true) })
		a.kubeSummary(c.Key("pods"), "Pods not ready", unhealthy, len(pods.Items), pods.Error == "", unhealthy > 0, func() { open(monitor.KubernetesPods, true, false) })
		available := slices.ContainsFunc(data.Workloads, func(g monitor.KubeWorkloadGroup) bool { return g.Error == "" })
		a.kubeSummary(c.Key("workloads"), "Workloads short of replicas", shortfall, workloads, available, shortfall > 0, func() { open(monitor.KubernetesDeployments, true, false) })
	})
	a.kubeSectionInfo(c, "Nodes", nodes.Namespace, nodes.Error, nodes.Limited)
	a.kubeSectionInfo(c, "Pods", pods.Namespace, pods.Error, pods.Limited)
	for _, group := range data.Workloads {
		a.kubeSectionInfo(c, group.Kind, group.Namespace, group.Error, group.Limited)
	}
	if ui.Button(c.Key("warnings"), a.T("Warning events")).MinHeight(38).FillWidth().Clicked() {
		open(monitor.KubernetesEvents, false, false)
	}
}

func (a *App) kubeSummary(c *ui.Context, label string, count, total int, available, abnormal bool, open func()) {
	t := c.Theme()
	tint := t.Success
	if abnormal {
		tint = t.Warning
	}
	button := ui.ButtonBase(c).Label(a.T(label)).Grow(1).Basis(144).MinWidth(96).MinHeight(94).
		Padding(10, 12).Radius(10).Background(t.Surface).Border(1, t.Border).Justify(ui.Start)
	if button.Hovered() || button.Focused() {
		button.Background(t.SurfaceHover).Border(1, tint)
	}
	button.Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Gap(5).Children(func() {
			ui.Text(c, a.T(label)).FontSize(11).FontWeight(600).TextColor(t.TextMuted)
			value := "—"
			if available {
				value = fmt.Sprintf("%d / %d", count, total)
			}
			ui.Text(c, value).FontSize(23).FontWeight(700).TextColor(t.Text)
			if available && total > 0 {
				a.kubeBar(c, label, float64(count), float64(total), tint)
			}
		})
	})
	if button.Clicked() {
		open()
	}
}

func (a *App) kubeCard(c *ui.Context) ui.Element {
	t := c.Theme()
	return ui.Column(c).FillWidth().MinWidth(0).Padding(11, 12).Gap(7).Radius(9).Background(t.Surface).Border(1, t.Border)
}

func (a *App) kubeIssue(c *ui.Context, title, detail string) {
	if detail != "" {
		ui.Column(c).FillWidth().MinWidth(0).Padding(8, 10).Gap(3).Radius(7).Background(c.Theme().Warning.Alpha(0.10)).Children(func() {
			ui.Text(c, a.T(title)).FontSize(12).Bold()
			ui.Text(c, a.T(detail)).FontSize(11).TextColor(c.Theme().TextMuted).Selectable()
		})
	}
}

func (a *App) kubeSectionInfo(c *ui.Context, label, namespace, issue string, limited bool) {
	a.kubeIssue(c, label, issue)
	if namespace != "" {
		a.kubeCaption(c, a.T("%s · Namespace: %s", a.T(label), namespace))
	}
	if limited {
		a.kubeCaption(c, a.T("%s · Counts include up to 500 resources.", a.T(label)))
	}
}

func (a *App) kubeCaption(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(11).TextColor(c.Theme().TextMuted).MinWidth(0)
}

func (a *App) kubeHeading(c *ui.Context, name, namespace, status string, abnormal bool) {
	t := c.Theme()
	ui.Row(c).FillWidth().Wrap().Gap(6).AlignItems(ui.Start).Children(func() {
		ui.Column(c).Grow(1).Basis(120).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, name).FontWeight(600).FontSize(13).Selectable().MinWidth(0)
			if namespace != "" {
				a.kubeCaption(c, namespace)
			}
		})
		if status != "" {
			ink := t.Success
			if abnormal {
				ink = t.Warning
			}
			ui.Text(c, status).FontSize(11).FontWeight(600).Padding(3, 7).Radius(6).
				Background(ink.Alpha(0.13)).TextColor(ink).MaxWidthPercent(100).MinWidth(0)
		}
	})
}

func (a *App) kubeBar(c *ui.Context, label string, value, maximum float64, tint ui.Color) {
	fraction := float32(min(1, max(0, value/maximum)))
	bar := ui.Box(c.Key(label)).FillWidth().Height(6).Radius(3).Background(c.Theme().Border).
		Role(ui.RoleProgress).Label(a.T(label)).Range(0, maximum, min(value, maximum))
	if !c.Preferences().ReduceMotion {
		fraction = bar.Animate("fraction", fraction, 150*time.Millisecond)
	}
	bar.Draw(func(p *ui.Painter, r ui.Rect) {
		if fraction > 0 {
			r.W *= fraction
			p.Fill(r, tint, 3)
		}
	})
}

func kubeCPU(value float64) string {
	if value >= 1 {
		return fmt.Sprintf("%.2f", value)
	}
	if value > 0 && value < 0.001 {
		return "<1m"
	}
	return fmt.Sprintf("%.0fm", value*1000)
}

func kubeBytes(value float64) string {
	if value >= math.MaxInt64 {
		return formatBytes(math.MaxInt64)
	}
	return formatBytes(int64(max(0, value)))
}

func (a *App) kubeMetric(c *ui.Context, label string, value, total float64, format func(float64) string, tint ui.Color) {
	info := format(value)
	if total > 0 {
		info = a.T("%s / %s · %.0f%%", info, format(total), 100*value/total)
	}
	ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
		ui.Text(c, a.T(label)).FontSize(11).FontWeight(600).Grow(1).MinWidth(0)
		a.kubeCaption(c, info)
	})
	if total > 0 {
		a.kubeBar(c, label, value, total, tint)
	}
}
