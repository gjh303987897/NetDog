package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/theme"
)

func (a *App) persistentSSHView(c *ui.Context, colors theme.Palette) {
	workspace := &a.persistentSSH
	if len(workspace.records) > 0 {
		c.After(persistentSSHInterval)
	}
	a.connectionListPage(c.Key("persistent-ssh-workspace"), colors, "Persistent sessions", "Saved persistent sessions",
		"Search persistent sessions", &workspace.query, func(c *ui.Context, height float32) {
			if a.mobile != nil {
				a.connectionBackButton(c.Key("back"), height, func() { a.showMobilePage(a.mobile.page) })
			}
			label := a.T("Refresh")
			if connectionToolbarButton(c.Key("refresh"), iconRefresh, label, label, height).
				Disabled(workspace.poll != nil || len(workspace.records) == 0).Clicked() {
				workspace.nextPoll = time.Time{}
			}
		}, func(c *ui.Context) {
			if !workspace.feedback.Empty() {
				ui.Text(c, workspace.feedback.Text(a.Locale())).FontSize(12).TextColor(c.Theme().TextMuted)
			}
			query := strings.ToLower(strings.TrimSpace(workspace.query))
			var records []domain.PersistentSSHSession
			for i := len(workspace.records) - 1; i >= 0; i-- {
				record := workspace.records[i]
				if !strings.Contains(strings.ToLower(record.Name), query) {
					host, route := a.persistentSSHHost(record)
					if route == nil || (!strings.Contains(strings.ToLower(host.Label), query) &&
						!strings.Contains(strings.ToLower(host.Address()), query)) {
						continue
					}
				}
				records = append(records, record)
			}
			if len(records) == 0 {
				a.managementListEmpty(c, workspace.query, "No persistent SSH sessions. Open one or run a persistent task from an SSH host’s connection options.")
			}
			connectionCards(c, records, func(c *ui.Context, record domain.PersistentSSHSession) {
				a.persistentSSHCard(c.Key(record.Name), colors, record)
			})
		})
}

func (a *App) persistentSSHCard(c *ui.Context, colors theme.Palette, record domain.PersistentSSHSession) {
	host, route := a.persistentSSHHost(record)
	status := a.persistentSSH.status[record.Name]
	address := ""
	metadata := a.T("The saved SSH route has changed.")
	if route == nil {
		status = domain.PersistentTaskStatus{State: domain.TaskUnknown}
	} else {
		address = host.Label + " · " + host.Address()
		metadata = ""
	}
	label, color := a.T("Task status unavailable"), c.Theme().TextMuted
	switch status.State {
	case domain.TaskRunning:
		label, color = a.T("Task running"), c.Theme().Accent
	case domain.TaskCompleted:
		label, color = a.T("Task completed"), c.Theme().Success
	case domain.TaskFailed:
		label, color = a.T("Task stopped with an error"), c.Theme().Danger
		if status.ExitCode != nil {
			label += " · " + a.T("Exit code: %d", *status.ExitCode)
		} else if status.Signal != "" {
			label += " · " + a.T("Signal: %s", status.Signal)
		}
	case domain.TaskMissing:
		label = a.T("Remote session not found")
	default:
		if route != nil && a.persistentSSH.poll != nil && status.State == "" {
			label = a.T("Checking task status…")
		}
	}
	open := func() { a.openPersistentSSHTerminal(record, host) }
	enabled := route != nil && status.State != domain.TaskMissing
	connectionCardSlot(c).Children(func() {
		content := connectionCardContent{
			name: record.Name, address: address, metadata: metadata, status: label, statusColor: color,
			badge: func() { connectionIconBadge(c, iconClock, c.Theme().Accent) },
		}
		a.connectionCard(c, colors, content, enabled, false, a.T("Options for %s", record.Name), func(m *ui.Menu) {
			if m.Item(a.T("Open terminal")).Disabled(!enabled).Chosen() {
				open()
			}
		}, open)
	})
}

func (a *App) openPersistentSSHTerminal(record domain.PersistentSSHSession, host domain.Host) {
	for _, tab := range a.Sessions {
		if tab.SSHSessionName == record.Name {
			a.SelectSession(tab.ID)
			if s := a.sshSessions[tab.ID]; tab.Status == domain.SessionClosed && s != nil && s.dial == nil {
				a.dialSSHSession(tab.ID, s, false)
			}
			if a.mobile != nil {
				a.showMobilePage(mobileSessions)
			}
			return
		}
	}
	a.openHostWithTmux(host, true, record.Name)
	if a.mobile != nil {
		a.showMobilePage(mobileSessions)
	}
}

func (a *App) persistentTaskDialog(c *ui.Context) {
	draft := a.persistentSSH.draft
	if draft == nil {
		return
	}
	open, busy := true, draft.cancel != nil
	title := a.T("Run persistent task")
	ui.Modal(c.Key("persistent-task"), &open, func() {
		ui.Column(c).Width(420).Gap(10).Children(func() {
			ui.Text(c, title).FontSize(20).Bold()
			ui.Text(c, draft.host.Label+" · "+draft.host.Address()).SingleLine()
			ui.Text(c, a.T("The task runs on the SSH host and keeps its exit status after you disconnect.")).FontSize(12)
			ui.TextArea(c, &draft.command).Label(a.T("Shell command")).Placeholder(a.T("Shell command")).
				FillWidth().Lines(2, 4).Font("monospace").Disabled(busy)
			if busy {
				ui.Text(c, a.T("Starting task…"))
			} else if draft.failed != "" {
				ui.Text(c, draft.failed).FontSize(12).TextColor(c.Theme().Danger)
			}
			ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("Cancel")).Height(44).Disabled(busy).Clicked() && open {
					a.persistentSSH.draft = nil
				}
				disabled := busy || len(draft.command) > 8192 || strings.TrimSpace(draft.command) == ""
				if ui.PrimaryButton(c, a.T("Start task")).Height(44).Disabled(disabled).Clicked() && open {
					a.launchPersistentTask(draft)
				}
			})
		})
	}).Label(title)
	if !open && !busy {
		a.persistentSSH.draft = nil
	}
}
