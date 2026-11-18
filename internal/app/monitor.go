package app

import (
	"context"
	"runtime"
	"time"

	"netcatty/internal/domain"
	"netcatty/internal/monitor"
	sshTransport "netcatty/internal/transport/ssh"
)

type monitorState struct {
	Snapshot domain.SystemSnapshot
	Error    string
	Notice   string
}

type monitorRun struct {
	id     string
	conn   *sshTransport.Conn
	cancel context.CancelFunc
}

func (a *App) MonitorOpen() bool {
	return a.monitorOpen // Called on the state/UI thread.
}

func (a *App) ToggleMonitor() {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	a.monitorOpen = !a.monitorOpen
	if a.mobile != nil && !a.monitorOpen {
		a.pendingTerminalFocus = a.Active
	}
	a.reconcileMonitor()
	a.refresh()
}

func (a *App) toggleSessionMonitor(id string) {
	// A split pane's button first targets that pane. If another pane's monitor
	// is already open, retarget it instead of hiding it.
	if a.monitorOpen && a.Active != id {
		a.SelectSession(id)
		return
	}
	a.SelectSession(id)
	a.ToggleMonitor()
}

func (a *App) monitorVisible() bool {
	if a.mobile != nil && a.mobile.page != mobileSessions {
		return false
	}
	return a.monitorOpen && a.Section == SectionHosts && !a.sftpOpen &&
		!a.hostEditor && len(a.Sessions) > 0
}

// reconcileMonitor runs under the application state lock. It also catches tab
// changes, split-pane focus, async connection readiness and navigation away.
func (a *App) reconcileMonitor() {
	session, exists := a.session(a.Active)
	if !a.monitorVisible() || !exists {
		a.stopMonitor("")
		return
	}
	conn := a.sessionConns[session.ID]
	if run := a.monitorRun; run != nil &&
		(run.id != session.ID || run.conn != conn || session.Status != domain.SessionConnected) {
		a.stopMonitor("")
	}
	if a.monitorRun != nil {
		return
	}
	switch {
	case session.Status == domain.SessionClosed:
		a.monitorData[session.ID] = monitorState{Notice: "Terminal session is closed."}
		return
	case session.Status != domain.SessionConnected:
		a.monitorData[session.ID] = monitorState{Notice: "Waiting for the terminal connection…"}
		return
	case !session.Local && conn == nil:
		a.monitorData[session.ID] = monitorState{Notice: "Monitoring requires a local or SSH session."}
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &monitorRun{id: session.ID, conn: conn, cancel: cancel}
	a.monitorRun = run
	a.monitorData[session.ID] = monitorState{}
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
			if a.monitorRun != run || ctx.Err() != nil {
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
	if run := a.monitorRun; run != nil && (id == "" || run.id == id) {
		run.cancel()
		a.monitorRun = nil
	}
}
