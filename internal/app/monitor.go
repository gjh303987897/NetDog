package app

import (
	"context"
	"strings"
	"time"

	sshTransport "netcatty/internal/transport/ssh"
)

type monitorRow struct {
	Title  string
	Text   string
	Notice bool
}

var monitorCommands = []struct {
	Title   string
	Command string
}{
	{"Load", "cat /proc/loadavg 2>/dev/null || uptime"},
	{"Memory", "free -m 2>/dev/null || vm_stat"},
	{"Disk", "df -P / 2>/dev/null | tail -1"},
	{"Processes", "ps -eo pid,pcpu,pmem,comm --sort=-pcpu 2>/dev/null | head -6 || ps -Ao pid,pcpu,pmem,comm | head -6"},
}

// MonitorOpen reports whether the monitor panel is visible.
func (a *App) MonitorOpen() bool {
	a.monitorMu.Lock()
	defer a.monitorMu.Unlock()
	return a.monitorOpen
}

// ToggleMonitor shows or hides the monitor and starts sampling.
func (a *App) ToggleMonitor() {
	a.monitorMu.Lock()
	a.monitorOpen = !a.monitorOpen
	open := a.monitorOpen
	a.monitorMu.Unlock()
	if open {
		a.StartMonitor(a.Active)
	} else {
		a.stopMonitor(a.Active)
	}
	a.refresh()
}

// MonitorRows returns the latest snapshot for a session.
func (a *App) MonitorRows(id string) []monitorRow {
	a.monitorMu.Lock()
	defer a.monitorMu.Unlock()
	return append([]monitorRow(nil), a.monitorData[id]...)
}

// StartMonitor samples an SSH session until it closes or is stopped.
func (a *App) StartMonitor(id string) {
	if id == "" {
		return
	}
	a.monitorMu.Lock()
	if existing := a.monitorStop[id]; existing != nil {
		close(existing)
	}
	stop := make(chan struct{})
	a.monitorStop[id] = stop
	a.monitorMu.Unlock()
	a.stateMu.Lock()
	conn := a.sessionConns[id]
	a.stateMu.Unlock()
	if conn == nil {
		a.monitorMu.Lock()
		a.monitorData[id] = []monitorRow{{Title: "Monitor", Text: "SSH session is not ready.", Notice: true}}
		a.monitorMu.Unlock()
		a.refresh()
		return
	}
	go func() {
		defer func() {
			a.monitorMu.Lock()
			if a.monitorStop[id] == stop {
				delete(a.monitorStop, id)
			}
			a.monitorMu.Unlock()
		}()
		for {
			a.collectMonitor(conn, id)
			select {
			case <-stop:
				return
			case <-time.After(3 * time.Second):
			}
		}
	}()
}

func (a *App) stopMonitor(id string) {
	a.monitorMu.Lock()
	if stop := a.monitorStop[id]; stop != nil {
		close(stop)
		delete(a.monitorStop, id)
	}
	a.monitorMu.Unlock()
}

func (a *App) collectMonitor(conn *sshTransport.Conn, id string) {
	rows := make([]monitorRow, 0, len(monitorCommands))
	for _, item := range monitorCommands {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		output, err := conn.Exec(ctx, item.Command)
		cancel()
		text := strings.TrimSpace(string(output))
		if err != nil && text == "" {
			text = err.Error()
		}
		if len(text) > 4000 {
			text = text[:4000] + "…"
		}
		rows = append(rows, monitorRow{Title: item.Title, Text: text})
	}
	a.monitorMu.Lock()
	a.monitorData[id] = rows
	a.monitorMu.Unlock()
	a.refresh()
}
