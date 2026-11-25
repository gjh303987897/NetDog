package app

import (
	"context"
	"runtime"
	"time"

	"netdog/internal/domain"
	"netdog/internal/monitor"
	sshTransport "netdog/internal/transport/ssh"
)

type monitorState struct {
	Snapshot        domain.SystemSnapshot
	Error           string
	Notice          string
	InventoryKind   monitor.Inspection
	Inventory       monitor.Inventory
	InventorySearch string
	InventoryError  string
	InventoryBusy   bool
}

type monitorRun struct {
	id                  string
	conn                *sshTransport.Conn
	cancel              context.CancelFunc
	ctx                 context.Context
	cancelInventory     context.CancelFunc
	inventoryGeneration uint64
}

func (a *App) MonitorOpen() bool {
	if a.mobile != nil {
		return a.monitorOpen
	}
	return a.toolPaneID(a.Active, toolMonitor) != ""
}

func (a *App) ToggleMonitor() {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	if session, ok := a.session(a.Active); !ok || !session.IsTerminal() {
		return
	}
	if a.mobile == nil {
		a.toggleSessionMonitor(a.Active)
		return
	}
	a.monitorOpen = !a.monitorOpen
	if !a.monitorOpen {
		a.pendingTerminalFocus = a.Active
	}
	a.reconcileMonitor()
	a.refresh()
}

func (a *App) toggleSessionMonitor(id string) {
	if session, ok := a.session(id); !ok || !session.IsTerminal() {
		return
	}
	if paneID := a.toolPaneID(id, toolMonitor); paneID != "" {
		a.closeToolPane(paneID)
	} else {
		if !a.canAddToolPane(id, toolMonitor) {
			return
		}
		a.addToolPane(id, toolMonitor)
	}
	a.reconcileMonitor()
	a.refresh()
}

func (a *App) monitorVisible(id string) bool {
	if a.Section != SectionHosts || a.sftpOpen || a.hostEditor || id == "" {
		return false
	}
	if a.mobile != nil {
		return a.monitorOpen && a.mobile.page == mobileSessions && id == a.Active
	}
	return a.workspaceRoot(id) == a.workspaceRoot(a.Active) && a.toolPaneID(id, toolMonitor) != ""
}

// reconcileMonitor runs under the application state lock. It also catches tab
// changes, async connection readiness and navigation away.
func (a *App) reconcileMonitor() {
	for id, run := range a.monitorRuns {
		session, exists := a.session(id)
		if !exists || !a.monitorVisible(id) || run.conn != a.sessionConns[id] || session.Status != domain.SessionConnected {
			a.stopMonitor(id)
		}
	}
	if a.mobile != nil {
		a.ensureMonitor(a.Active)
		return
	}
	for _, tool := range a.toolPanes {
		if tool.kind == toolMonitor {
			a.ensureMonitor(tool.owner)
		}
	}
}

func (a *App) ensureMonitor(id string) {
	session, exists := a.session(id)
	if !exists || !session.IsTerminal() || !a.monitorVisible(id) || a.monitorRuns[id] != nil {
		return
	}
	conn := a.sessionConns[session.ID]
	switch {
	case session.Status == domain.SessionClosed:
		a.monitorData[session.ID] = monitorState{Notice: "Terminal session is closed."}
		return
	case session.Status != domain.SessionConnected:
		state := a.monitorData[session.ID]
		state.Notice = "Waiting for the terminal connection…"
		a.monitorData[session.ID] = state
		return
	case !session.Local && conn == nil:
		a.monitorData[session.ID] = monitorState{Notice: "Monitoring requires a local or SSH session."}
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &monitorRun{id: session.ID, conn: conn, cancel: cancel, ctx: ctx}
	a.monitorRuns[id] = run
	previous := a.monitorData[session.ID]
	a.monitorData[session.ID] = monitorState{}
	a.rememberMonitorInventory(id, previous)
	execute, platform := monitor.LocalExec, runtime.GOOS
	if !session.Local {
		platform = "" // Detect the final SSH target, never the desktop or jump.
		execute = func(ctx context.Context, command string) ([]byte, error) {
			return conn.ExecLimited(ctx, command, monitor.MaxOutput)
		}
	}
	go a.sampleMonitor(ctx, run, monitor.New(execute, platform))
}

func (a *App) sampleMonitor(ctx context.Context, run *monitorRun, collector *monitor.Collector) {
	for {
		call, cancel := context.WithTimeout(ctx, 10*time.Second)
		snapshot, err := collector.Sample(call)
		cancel()
		if ctx.Err() != nil {
			return
		}
		a.update(func() {
			if a.monitorRuns[run.id] != run || ctx.Err() != nil {
				return
			}
			state := a.monitorData[run.id]
			if err != nil {
				state.Error = err.Error()
			} else {
				state.Snapshot, state.Error, state.Notice = snapshot, "", ""
			}
			a.monitorData[run.id] = state
		})
		delay := 3 * time.Second
		if err != nil {
			delay = 10 * time.Second
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (a *App) stopMonitor(id string) {
	if id != "" {
		if run := a.monitorRuns[id]; run != nil {
			run.cancel()
			delete(a.monitorRuns, id)
		}
		return
	}
	for _, run := range a.monitorRuns {
		run.cancel()
	}
	clear(a.monitorRuns)
}
