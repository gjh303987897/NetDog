package app

import (
	"context"
	"fmt"
	"net"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/monitor"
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
	}
	state.InventoryKind, state.InventoryError, state.InventoryBusy = kind, "", kind != ""
	a.monitorData[id] = state
	if kind == "" {
		return
	}
	ctx, cancel := context.WithTimeout(run.ctx, 10*time.Second)
	run.cancelInventory = cancel
	run.inventoryGeneration++
	generation := run.inventoryGeneration
	execute, platform := monitor.LocalExec, runtime.GOOS
	if run.conn != nil {
		platform = ""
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
			if err != nil {
				state.InventoryError = err.Error()
			} else {
				state.Inventory = inventory
			}
			a.monitorData[id] = state
		})
	}()
}

func (a *App) monitorInventoryPicker(c *ui.Context, id string, state monitorState) {
	view := string(state.InventoryKind)
	ui.Row(c).Gap(6).FillWidth().Children(func() {
		if a.selectValue(c, &view, []string{"", string(monitor.Processes), string(monitor.Listeners)},
			[]string{"System metrics", "Processes", "Listening ports"}, "System monitor view").Grow(1).MinWidth(0).Height(40).Changed() {
			a.monitorInventory(id, monitor.Inspection(view))
			c.Invalidate()
		}
		if state.InventoryKind != "" && ui.Button(c, "↻").Label(a.T("Refresh")).Height(40).Disabled(state.InventoryBusy).Clicked() {
			a.monitorInventory(id, state.InventoryKind)
		}
	})
}

func (a *App) monitorInventoryView(c *ui.Context, id string, state monitorState) {
	search := state.InventorySearch
	label := "Filter by name, PID or port"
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
	ui.Text(c, a.T("Updated at %s", inventory.At.Format("15:04:05"))).FontSize(10).TextColor(c.Theme().TextMuted)
	if inventory.Limited {
		ui.Text(c, a.T("Showing the first 500 entries.")).FontSize(11).TextColor(c.Theme().TextMuted)
	}
	filter := strings.ToLower(strings.TrimSpace(search))
	matched := false
	row := func(name, detail string) {
		if strings.Contains(strings.ToLower(name+" "+detail), filter) {
			matched = true
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				ui.Text(c, name).Bold().SingleLine().MinWidth(0)
				ui.Text(c, detail).FontSize(11).SingleLine().MinWidth(0).TextColor(c.Theme().TextMuted)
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
	if !matched {
		ui.Text(c, a.T("No matching entries.")).TextColor(c.Theme().TextMuted)
	}
}

func (a *App) rememberMonitorInventory(id string, state monitorState) {
	if state.InventoryKind != "" {
		a.monitorInventory(id, state.InventoryKind)
		latest := a.monitorData[id]
		latest.InventorySearch = state.InventorySearch
		a.monitorData[id] = latest
	}
}
