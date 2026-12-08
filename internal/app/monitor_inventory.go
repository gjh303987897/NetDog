package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/monitor"
)

func (a *App) monitorInventory(id string, kind monitor.Inspection) {
	run := a.monitorRuns[id]
	if run == nil {
		return
	}
	if run.cancelInventory != nil {
		run.cancelInventory()
	}
	state := a.monitorData[id]
	if state.InventoryKind != kind {
		state.Inventory, state.InventorySearch = monitor.Inventory{}, ""
		state.KubeIssuesOnly, state.KubePressure = false, false
		state.KubeRefreshAt = time.Time{}
	}
	state.InventoryKind, state.InventoryError, state.InventoryBusy = kind, "", kind != ""
	a.monitorData[id] = state
	if kind == "" {
		return
	}
	timeout := 10 * time.Second
	if monitor.IsKubernetes(kind) {
		timeout = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(run.ctx, timeout)
	run.cancelInventory = cancel
	run.inventoryGeneration++
	generation := run.inventoryGeneration
	execute, platform := monitor.LocalExec, runtime.GOOS
	if run.conn != nil {
		platform = state.Snapshot.Platform
		execute = func(ctx context.Context, cmd string) ([]byte, error) {
			return run.conn.ExecLimited(ctx, cmd, monitor.MaxOutput)
		}
	}
	go func() {
		inventory, err := monitor.New(execute, platform).Inspect(ctx, kind)
		defer cancel()
		a.update(func() {
			if a.monitorRuns[id] != run || run.inventoryGeneration != generation || a.monitorData[id].InventoryKind != kind {
				return
			}
			state := a.monitorData[id]
			state.InventoryBusy = false
			if monitor.IsKubernetes(kind) {
				state.KubeRefreshAt = time.Now().Add(kubernetesRefreshInterval)
			}
			if err != nil {
				state.InventoryError = a.monitorInspectionError(err)
				state.KubeTrend.collect(kind, monitor.Inventory{})
			} else {
				state.Inventory = inventory
				state.KubeTrend.collect(kind, inventory)
			}
			a.monitorData[id] = state
		})
	}()
}

func (a *App) monitorInspectionError(err error) string {
	var missing *monitor.MissingToolError
	switch {
	case errors.As(err, &missing):
		return a.T("%s was not found on the target.", missing.Tool)
	case errors.Is(err, monitor.ErrInspectionUnsupported):
		return a.T("This view is unavailable on the target operating system.")
	case errors.Is(err, context.DeadlineExceeded):
		return a.T("The inventory query timed out.")
	default:
		return a.T(err.Error())
	}
}

var dockerViews = []string{string(monitor.DockerContainers), string(monitor.DockerImages)}
var kubernetesViews = []string{string(monitor.KubernetesOverview), string(monitor.KubernetesNodes), string(monitor.KubernetesPods),
	string(monitor.KubernetesEvents), string(monitor.KubernetesDeployments), string(monitor.KubernetesServices), string(monitor.KubernetesStorage)}

func (a *App) monitorInventoryPicker(c *ui.Context, id string, state monitorState) {
	view := string(state.InventoryKind)
	var options, labels []string
	var categoryLabel string
	switch state.InventoryKind {
	case monitor.DockerContainers, monitor.DockerImages:
		view, options, labels = string(monitor.DockerContainers), dockerViews, []string{"Containers", "Images"}
		categoryLabel = "Docker resource"
	case monitor.KubernetesOverview, monitor.KubernetesNodes, monitor.KubernetesPods, monitor.KubernetesEvents, monitor.KubernetesDeployments, monitor.KubernetesServices, monitor.KubernetesStorage:
		view, options, labels = string(monitor.KubernetesOverview), kubernetesViews, []string{"Cluster overview", "Nodes", "Pods", "Warning events", "Workloads", "Kubernetes services", "Persistent storage"}
		categoryLabel = "Kubernetes resource"
	}
	changed := false
	ui.Row(c).Gap(6).FillWidth().Children(func() {
		if a.selectValue(c, &view,
			[]string{"", string(monitor.Processes), string(monitor.Listeners), string(monitor.Services),
				string(monitor.Tmux), string(monitor.DockerContainers), string(monitor.KubernetesOverview)},
			[]string{"System metrics", "Processes", "Listening ports", "System services", "tmux sessions", "Docker", "Kubernetes"},
			"System monitor view").Grow(1).MinWidth(0).Height(40).Changed() {
			changed = true
			a.monitorInventory(id, monitor.Inspection(view))
			c.Invalidate()
		}
		if state.InventoryKind != "" && ui.Button(c, "↻").Label(a.T("Refresh")).Height(40).Disabled(state.InventoryBusy).Clicked() && !changed {
			a.monitorInventory(id, state.InventoryKind)
		}
	})
	resource := string(state.InventoryKind)
	if !changed && len(options) > 0 &&
		a.selectValue(c, &resource, options, labels, categoryLabel).FillWidth().Height(40).Changed() {
		a.monitorInventory(id, monitor.Inspection(resource))
		c.Invalidate()
	}
}

func (a *App) monitorInventoryView(c *ui.Context, id string, state monitorState) {
	if monitor.IsKubernetes(state.InventoryKind) {
		a.kubernetesView(c, id, state)
		return
	}
	search := state.InventorySearch
	label := "Filter entries"
	if state.InventoryKind == monitor.Processes || state.InventoryKind == monitor.Listeners {
		label = "Filter by name, PID or port"
	}
	if ui.TextInput(c, &search).Label(a.T(label)).Placeholder(a.T(label)).FillWidth().Height(40).Changed() {
		latest := a.monitorData[id]
		latest.InventorySearch = search
		a.monitorData[id] = latest
	}
	if state.InventoryBusy {
		ui.Spinner(c).Label(a.T("Collecting system inventory…"))
	}
	if state.InventoryError != "" {
		ui.Text(c, a.T("Could not load system inventory")).TextColor(c.Theme().Danger)
		ui.Text(c, state.InventoryError).FontSize(11).Selectable()
	}
	inventory := state.Inventory
	if inventory.At.IsZero() {
		return
	}
	timeLabel := "Updated at %s"
	if state.InventoryError != "" {
		timeLabel = "Last successful sample: %s"
	}
	ui.Text(c, a.T(timeLabel, inventory.At.Format("15:04:05"))).FontSize(10).TextColor(c.Theme().TextMuted)
	if inventory.Limited {
		ui.Text(c, a.T("Showing the first 500 entries.")).FontSize(11).TextColor(c.Theme().TextMuted)
	}
	filter := strings.ToLower(strings.TrimSpace(search))
	matched := false
	row := func(name, detail string) {
		if strings.Contains(strings.ToLower(name+" "+detail), filter) {
			matched = true
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				ui.Text(c, name).Bold().Selectable().MinWidth(0)
				if detail != "" {
					ui.Text(c, detail).FontSize(11).Selectable().MinWidth(0).TextColor(c.Theme().TextMuted)
				}
			})
		}
	}
	for _, p := range inventory.Processes {
		detail := fmt.Sprintf("PID %d · %s", p.PID, formatBytes(p.Memory))
		if p.User != "" {
			detail += " · " + p.User
		}
		row(p.Name, detail)
	}
	for _, listener := range inventory.Listeners {
		owner := a.T("Owner unavailable")
		if listener.PID > 0 {
			owner = fmt.Sprintf("PID %d", listener.PID)
			if listener.Name != "" {
				owner += " · " + listener.Name
			}
		}
		row(strings.ToUpper(listener.Protocol)+" "+net.JoinHostPort(listener.Address, strconv.Itoa(listener.Port)), owner)
	}
	for _, entry := range inventory.Entries {
		status, detail := entry.Status, entry.Detail
		switch state.InventoryKind {
		case monitor.Services:
			if _, err := strconv.Atoi(status); err == nil {
				status = a.T("Last exit status: %s", status)
			}
		}
		if status != "" && detail != "" {
			status += " · " + detail
		} else if detail != "" {
			status = detail
		}
		row(entry.Name, status)
	}
	for _, session := range inventory.TmuxSessions {
		row(session.Name, a.T("Windows: %d · Attached clients: %d", session.Windows, session.Clients))
	}
	if !matched {
		ui.Text(c, a.T("No matching entries.")).TextColor(c.Theme().TextMuted)
	}
}

func (a *App) rememberMonitorInventory(id string, state monitorState) {
	if state.InventoryKind != "" {
		a.monitorInventory(id, state.InventoryKind)
		latest := a.monitorData[id]
		latest.InventorySearch, latest.KubeIssuesOnly, latest.KubePressure = state.InventorySearch, state.KubeIssuesOnly, state.KubePressure
		a.monitorData[id] = latest
	}
}
