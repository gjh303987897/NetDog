package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

func (a *App) persistentSSHView(c *ui.Context, mobile bool) {
	workspace := &a.persistentSSH
	if len(workspace.records) > 0 {
		c.After(persistentSSHInterval)
	}
	ui.Column(c.Key("persistent-ssh-workspace")).Fill().MinHeight(0).Children(func() {
		ui.Row(c).FillWidth().Padding(8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			if mobile && ui.Button(c, a.T("Back")).Height(44).Clicked() {
				a.showMobilePage(a.mobile.page)
			}
			ui.Text(c, a.T("Persistent sessions")).Bold().FontSize(20).Grow(1).MinWidth(0)
			if ui.Button(c, a.T("Refresh")).Height(44).
				Disabled(workspace.poll != nil || len(workspace.records) == 0).Clicked() {
				workspace.nextPoll = time.Time{}
			}
		})
		ui.Divider(c)
		if !workspace.feedback.Empty() {
			ui.Text(c, workspace.feedback.Text(a.Locale())).Padding(8, 12).FontSize(12).TextColor(c.Theme().TextMuted)
		}
		ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(12).Gap(10).Children(func() {
				if len(workspace.records) == 0 {
					ui.Text(c, a.T("No persistent SSH sessions. Open one or run a persistent task from an SSH host’s connection options.")).
						TextColor(c.Theme().TextMuted)
				}
				for i := len(workspace.records) - 1; i >= 0; i-- {
					record := workspace.records[i]
					a.persistentSSHRow(c.Key(record.Name), record)
				}
			})
		})
	})
}

func (a *App) persistentSSHRow(c *ui.Context, record domain.PersistentSSHSession) {
	host, route := a.persistentSSHHost(record)
	status := a.persistentSSH.status[record.Name]
	if route == nil {
		status = domain.PersistentTaskStatus{State: domain.TaskUnknown}
	}
	ui.Column(c).FillWidth().MinWidth(0).Gap(6).Padding(10).Radius(8).Background(c.Theme().Surface).Children(func() {
		ui.Text(c, record.Name).Bold()
		if route == nil {
			ui.Text(c, a.T("The saved SSH route has changed.")).FontSize(12).TextColor(c.Theme().TextMuted)
		} else {
			ui.Text(c, host.Label+" · "+host.Address()).SingleLine().FontSize(12).TextColor(c.Theme().TextMuted)
		}
		label, color := a.T("Task status unavailable"), c.Theme().TextMuted
		switch status.State {
		case domain.TaskRunning:
			label, color = a.T("Task running"), c.Theme().Accent
		case domain.TaskCompleted:
			label, color = a.T("Task completed"), c.Theme().Success
		case domain.TaskFailed:
			label, color = a.T("Task stopped with an error"), c.Theme().Danger
		case domain.TaskMissing:
			label = a.T("Remote session not found")
		default:
			if route != nil && a.persistentSSH.poll != nil && status.State == "" {
				label = a.T("Checking task status…")
			}
		}
		ui.Text(c, label).Bold().TextColor(color)
		if status.State == domain.TaskFailed && status.ExitCode != nil {
			ui.Text(c, a.T("Exit code: %d", *status.ExitCode)).FontSize(12).TextColor(color)
		} else if status.State == domain.TaskFailed && status.Signal != "" {
			ui.Text(c, a.T("Signal: %s", status.Signal)).FontSize(12).TextColor(color)
		}
		if ui.Button(c, a.T("Open terminal")).Height(44).
			Disabled(route == nil || status.State == domain.TaskMissing).Clicked() {
			a.openPersistentSSHTerminal(record, host)
		}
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
