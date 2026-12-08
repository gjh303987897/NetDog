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
	Telemetry       domain.SystemSnapshot
	Error           string
	Notice          string
	InventoryKind   monitor.Inspection
	Inventory       monitor.Inventory
	InventorySearch string
	InventoryError  string
	InventoryBusy   bool
	KubeIssuesOnly  bool
	KubePressure    bool
	KubeRefreshAt   time.Time
	KubeTrend       kubeTrend
}

type monitorRun struct {
	id                  string
	conn                *sshTransport.Conn
	cancel              context.CancelFunc
	ctx                 context.Context
	options             monitorOptions
	cancelInventory     context.CancelFunc
	inventoryGeneration uint64
}

type monitorOptions struct {
	panel           bool
	telemetry       time.Duration
	memoryBandwidth bool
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
	if a.mobile != nil {
		return a.monitorOpen && a.terminalWorkspaceVisible(id)
	}
	return a.toolPaneID(id, toolMonitor) != "" && a.terminalWorkspaceVisible(id)
}

func (a *App) terminalWorkspaceVisible(id string) bool {
	if a.Section != SectionHosts || a.sftpOpen || a.hostEditor || id == "" ||
		a.monitorSuspended || a.monitorWindowHidden {
		return false
	}
	if a.mobile != nil {
		return a.mobile.page == mobileSessions && id == a.Active
	}
	return a.workspaceRoot(id) == a.workspaceRoot(a.Active)
}

func (a *App) monitorOptions(id string) monitorOptions {
	options := monitorOptions{panel: a.monitorVisible(id)}
	prefs := a.Settings.TerminalTelemetry
	if a.sessionConns[id] != nil && a.terminalWorkspaceVisible(id) &&
		prefs.Shows(prefs.Selection()&^domain.TerminalMetricLatency) {
		options.telemetry = time.Duration(prefs.RefreshSeconds()) * time.Second
		options.memoryBandwidth = prefs.Shows(domain.TerminalMetricMemoryRead | domain.TerminalMetricMemoryWrite)
	}
	return options
}

func (a *App) SetMonitoringSuspended(suspended bool) {
	a.update(func() {
		a.monitorSuspended = suspended
		a.reconcileMonitor()
	})
}

// Reconcile on hide even when the native window doesn't draw another frame.
func (a *App) SetMonitoringWindowHidden(hidden bool) {
	a.update(func() {
		a.monitorWindowHidden = hidden
		a.reconcileMonitor()
	})
}

// reconcileMonitor runs under the application state lock. It also catches tab
// changes, async connection readiness and navigation away.
func (a *App) reconcileMonitor() {
	a.reconcileLatencyDisplay()
	for id, run := range a.monitorRuns {
		session, exists := a.session(id)
		if !exists || run.options != a.monitorOptions(id) || run.conn != a.sessionConns[id] || session.Status != domain.SessionConnected {
			a.stopMonitor(id)
		}
	}
	for _, session := range a.Sessions {
		a.ensureMonitor(session)
	}
}

func (a *App) reconcileLatencyDisplay() {
	prefs := a.Settings.TerminalTelemetry
	for id, session := range a.sshSessions {
		current := session.latencyDisplay.Load()
		if current == nil {
			continue // No authenticated connection has been attached yet.
		}
		var interval time.Duration
		if prefs.Shows(domain.TerminalMetricLatency) && a.sessionConns[id] != nil && a.terminalWorkspaceVisible(id) {
			interval = time.Duration(prefs.RefreshSeconds()) * time.Second
		}
		if interval != current.interval {
			session.latencyDisplay.Store(&sshLatencyDisplay{interval: interval, changed: make(chan struct{})})
			close(current.changed)
		}
	}
}

func (a *App) ensureMonitor(session domain.Session) {
	id := session.ID
	if !session.IsTerminal() || a.monitorRuns[id] != nil {
		return
	}
	options := a.monitorOptions(id)
	if !options.panel && (options.telemetry == 0 || session.Status != domain.SessionConnected) {
		return
	}
	conn := a.sessionConns[id]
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
	run := &monitorRun{id: id, conn: conn, cancel: cancel, ctx: ctx, options: options}
	a.monitorRuns[id] = run
	previous := a.monitorData[session.ID]
	a.monitorData[session.ID] = monitorState{}
	if options.panel {
		a.rememberMonitorInventory(id, previous)
	}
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
	options := run.options
	interval := options.telemetry
	if options.panel {
		if interval == 0 {
			interval = 3 * time.Second
		} else {
			interval = min(interval, 3*time.Second)
		}
	}
	var nextTelemetry time.Time
	for {
		started := time.Now()
		publish := options.telemetry != 0 && !started.Before(nextTelemetry)
		if publish {
			nextTelemetry = started.Add(options.telemetry)
		}
		call, cancel := context.WithTimeout(ctx, 10*time.Second)
		snapshot, err := collector.SampleWith(call, monitor.SampleOptions{
			GPU: options.panel, MemoryBandwidth: publish && options.memoryBandwidth,
		})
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
			if publish {
				state.Telemetry = snapshot
			}
			a.monitorData[run.id] = state
		})
		next := started.Add(interval)
		if !nextTelemetry.IsZero() && nextTelemetry.After(started) && nextTelemetry.Before(next) {
			next = nextTelemetry
		}
		delay := max(250*time.Millisecond, time.Until(next))
		if err != nil {
			delay = max(10*time.Second, delay)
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
			state := a.monitorData[id]
			state.Telemetry = domain.SystemSnapshot{}
			a.monitorData[id] = state
		}
		return
	}
	for _, run := range a.monitorRuns {
		run.cancel()
	}
	clear(a.monitorRuns)
}
