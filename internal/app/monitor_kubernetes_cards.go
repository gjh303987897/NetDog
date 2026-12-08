package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"netdog/internal/monitor"
)

func (a *App) kubeNodeCard(c *ui.Context, id string, node monitor.KubeNode) {
	t := c.Theme()
	a.kubeCard(c).Children(func() {
		status := "Ready"
		if !node.Ready() {
			status = "Node not ready"
		}
		a.kubeHeading(c, node.Name, node.Version, a.T(status), !node.Ready())
		for _, condition := range node.Conditions {
			if condition.Type == "Ready" && condition.Status != "True" || condition.Status == "True" && strings.HasSuffix(condition.Type, "Pressure") {
				ui.Text(c, a.T(condition.Type)+" · "+condition.Reason).FontSize(11).TextColor(t.Warning).Tooltip(condition.Message)
			}
		}
		if node.Sample == nil {
			a.kubeCaption(c, a.T("No CPU or memory sample."))
		} else {
			a.kubeMetric(c, "CPU usage", node.Sample.Usage.CPU, node.Allocatable.CPU, kubeCPU, t.Accent)
			a.kubeMetric(c, "Memory usage", node.Sample.Usage.Memory, node.Allocatable.Memory, kubeBytes, t.Success)
			a.kubeCaption(c, a.T("Relative to allocatable resources · Sample %s", node.Sample.At.Local().Format("15:04:05")))
		}
		a.kubernetesTrendControl(c, id, kubeTrendTarget{kind: monitor.KubernetesNodes, name: node.Name}, node.Sample)
	})
}

func (a *App) kubePodCard(c *ui.Context, id string, pod monitor.KubePod, events monitor.KubernetesSection[monitor.KubeEvent]) {
	t := c.Theme()
	card := a.kubeCard(c)
	expanded := ui.Local(card, "details", func() bool { return false })
	card.Children(func() {
		a.kubeHeading(c, pod.Name, pod.Namespace, pod.Status(), pod.Unhealthy())
		ready, total := 0, 0
		for _, container := range pod.Containers {
			if !container.Init {
				total++
				if container.Ready {
					ready++
				}
			}
		}
		ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
			a.kubeCaption(c, a.T("Ready containers %d/%d", ready, total))
			a.kubeCaption(c, a.T("Restarts: %d", pod.Restarts()))
			if pod.Node != "" {
				a.kubeCaption(c, pod.Node)
			}
		})
		if sample := pod.TotalUsage(); sample != nil {
			limits := kubeSampledLimits(pod)
			a.kubeMetric(c, "CPU usage", sample.Usage.CPU, limits.CPU, kubeCPU, t.Accent)
			a.kubeMetric(c, "Memory usage", sample.Usage.Memory, limits.Memory, kubeBytes, t.Success)
			if limits.CPU > 0 || limits.Memory > 0 {
				a.kubeCaption(c, a.T("Relative to sampled container limits"))
			}
			a.kubeCaption(c, a.T("Sample %s", sample.At.Local().Format("15:04:05")))
		} else {
			a.kubeCaption(c, a.T("No complete Pod usage sample."))
		}
		a.kubernetesTrendControl(c, id, kubeTrendTarget{kind: monitor.KubernetesPods, namespace: pod.Namespace, name: pod.Name, uid: pod.UID}, pod.TotalUsage())
		for _, condition := range pod.Conditions {
			if condition.Type == "PodScheduled" && condition.Status == "False" && condition.Message != "" {
				ui.Text(c, condition.Message).FontSize(11).TextColor(t.Warning).Selectable()
			}
		}
		label := "Container details and events"
		if *expanded {
			label = "Hide details"
		}
		if ui.Button(c.Key("details"), a.T(label)).Expanded(*expanded).MinHeight(36).FillWidth().Clicked() {
			*expanded = !*expanded
			c.Invalidate()
		}
		if !*expanded {
			return
		}
		for _, container := range pod.Containers {
			ui.Divider(c)
			ui.Column(c.Key([1]string{container.Name})).FillWidth().MinWidth(0).Gap(5).Children(func() {
				name := container.Name
				if container.Init {
					name = a.T("%s · Init container", name)
				}
				status := container.State
				if status == "" && container.Ready {
					status = a.T("Ready")
				}
				a.kubeHeading(c, name, a.T("Restarts: %d", container.Restarts), status, !container.Ready && status != "Completed")
				if container.ExitCode != "" {
					a.kubeCaption(c, a.T("Exit code: %s", container.ExitCode))
				}
				if container.LastExit != "" || container.LastExitCode != "" {
					a.kubeCaption(c, a.T("Previous exit: %s · Code %s", container.LastExit, container.LastExitCode))
				}
				a.kubeCaption(c, a.T("Requests · CPU %s / Memory %s", kubeConfigured(container.Requests.CPU, kubeCPU), kubeConfigured(container.Requests.Memory, kubeBytes)))
				a.kubeCaption(c, a.T("Limits · CPU %s / Memory %s", kubeConfigured(container.Limits.CPU, kubeCPU), kubeConfigured(container.Limits.Memory, kubeBytes)))
				if sample := container.Sample; sample != nil {
					a.kubeMetric(c, "CPU usage", sample.Usage.CPU, container.Limits.CPU, kubeCPU, t.Accent)
					a.kubeMetric(c, "Memory usage", sample.Usage.Memory, container.Limits.Memory, kubeBytes, t.Success)
				}
			})
		}
		ui.Divider(c)
		ui.Text(c, a.T("Warning events")).FontSize(12).Bold()
		a.kubeSectionInfo(c, "Warning events", events.Namespace, events.Error, events.Limited)
		shown := 0
		for _, event := range events.Items {
			if event.Kind == "Pod" && event.Namespace == pod.Namespace && event.Object == pod.Name && (event.UID == "" || event.UID == pod.UID) {
				a.kubeEvent(c, event, false)
				shown++
				if shown == 5 {
					break
				}
			}
		}
		if shown == 0 && events.Error == "" {
			a.kubeCaption(c, a.T("No matching entries."))
		}
	})
}

func kubeSampledLimits(pod monitor.KubePod) monitor.KubeResource {
	var limits monitor.KubeResource
	cpuLimited, memoryLimited := true, true
	for _, container := range pod.Containers {
		if container.Sample == nil {
			continue
		}
		limits.CPU += container.Limits.CPU
		limits.Memory += container.Limits.Memory
		cpuLimited = cpuLimited && container.Limits.CPU > 0
		memoryLimited = memoryLimited && container.Limits.Memory > 0
	}
	if !cpuLimited {
		limits.CPU = 0
	}
	if !memoryLimited {
		limits.Memory = 0
	}
	return limits
}

func kubeConfigured(value float64, format func(float64) string) string {
	if value <= 0 {
		return "—"
	}
	return format(value)
}

func (a *App) kubeEvent(c *ui.Context, event monitor.KubeEvent, identity bool) {
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, event.Reason).FontSize(12).Bold().TextColor(c.Theme().Warning)
		if identity {
			a.kubeCaption(c, event.Namespace+" / "+event.Kind+" / "+event.Object)
		}
		if event.Message != "" {
			ui.Text(c, event.Message).FontSize(11).Selectable().MinWidth(0)
		}
		count := a.T("Occurrences: %d", event.Count)
		if !event.At.IsZero() {
			count += " · " + event.At.Local().Format("01-02 15:04:05")
		}
		a.kubeCaption(c, count)
	})
}

func kubeWorkloadIssue(kind string, work monitor.KubeWorkload) bool {
	switch kind {
	case "Job":
		return strings.Contains(work.Condition, "Failed")
	case "HPA":
		return work.Condition != ""
	default:
		return work.Ready < work.Desired
	}
}

func (a *App) kubeWorkloadCard(c *ui.Context, kind string, work monitor.KubeWorkload) {
	t := c.Theme()
	issue := kubeWorkloadIssue(kind, work)
	ink := t.Success
	if issue {
		ink = t.Warning
	}
	a.kubeCard(c).Children(func() {
		a.kubeHeading(c, work.Name, work.Namespace, work.Condition, issue)
		switch kind {
		case "Job":
			a.kubeCaption(c, a.T("Active %d · Completed %d · Failed %d", work.Current, work.Ready, work.Failed))
			a.kubeMetric(c, "Job completions", float64(work.Ready), float64(work.Desired), kubeCount, ink)
		case "HPA":
			if work.Target != "" {
				a.kubeCaption(c, a.T("Scale target: %s", work.Target))
			}
			a.kubeCaption(c, a.T("Replica range: %d–%d", work.MinReplicas, work.MaxReplicas))
			a.kubeMetric(c, "Current / desired replicas", float64(work.Current), float64(work.Desired), kubeCount, ink)
		default:
			a.kubeCaption(c, a.T("Current replicas: %d", work.Current))
			label := "Ready / desired replicas"
			if kind == "Deployment" {
				label = "Available / desired replicas"
			}
			a.kubeMetric(c, label, float64(work.Ready), float64(work.Desired), kubeCount, ink)
		}
	})
}

func kubeCount(n float64) string { return fmt.Sprintf("%.0f", n) }

func (a *App) kubeServiceCard(c *ui.Context, service monitor.KubeService) {
	a.kubeCard(c).Children(func() {
		a.kubeHeading(c, service.Name, service.Namespace, service.Type, service.HasEndpoints && service.Ready == 0)
		for _, value := range []string{service.IP, service.ExternalName, service.Ports} {
			if value != "" {
				a.kubeCaption(c, value)
			}
		}
		if service.Type == "ExternalName" {
			return
		}
		if !service.HasEndpoints {
			a.kubeCaption(c, a.T("No endpoint sample."))
		} else if service.Ready == 0 {
			ui.Text(c, a.T("No ready backends")).FontSize(12).TextColor(c.Theme().Warning)
			if service.Backends > 0 {
				a.kubeMetric(c, "Ready backends", 0, float64(service.Backends), kubeCount, c.Theme().Warning)
			}
		} else {
			a.kubeMetric(c, "Ready backends", float64(service.Ready), float64(service.Backends), kubeCount, c.Theme().Success)
		}
	})
}

func (a *App) kubeVolumeCard(c *ui.Context, volume monitor.KubeVolume) {
	a.kubeCard(c).Children(func() {
		a.kubeHeading(c, volume.Name, volume.Namespace, volume.Phase, volume.Phase != "Bound")
		if volume.Class != "" {
			a.kubeCaption(c, a.T("Storage class: %s", volume.Class))
		}
		if volume.Volume != "" {
			a.kubeCaption(c, a.T("Volume: %s", volume.Volume))
		}
		a.kubeCaption(c, a.T("Requested %s · Bound capacity %s", kubeConfigured(volume.Requested, kubeBytes), kubeConfigured(volume.Capacity, kubeBytes)))
		if sample := volume.Usage; sample != nil {
			ink := c.Theme().Accent
			if float64(sample.Used)/float64(sample.Capacity) >= 0.9 {
				ink = c.Theme().Warning
			}
			a.kubeMetric(c, "Volume usage", float64(sample.Used), float64(sample.Capacity), kubeBytes, ink)
			if !sample.At.IsZero() {
				a.kubeCaption(c, a.T("Sample %s", sample.At.Local().Format("15:04:05")))
			}
		} else {
			a.kubeCaption(c, a.T("No volume usage sample."))
		}
	})
}
