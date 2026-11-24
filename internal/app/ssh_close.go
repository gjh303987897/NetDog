package app

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	sshTransport "netdog/internal/transport/ssh"
)

type sshCloseDialog struct {
	id       string
	paneOnly bool
	cancel   context.CancelFunc
	failed   string
}

func (a *App) persistentSessionsToClose(id string, paneOnly bool) []domain.Session {
	var sessions []domain.Session
	for _, tab := range a.Sessions {
		if tab.ID != id && (paneOnly || tab.RootID != id) {
			continue
		}
		if s := a.sshSessions[tab.ID]; s != nil && s.tmux != "" &&
			(!s.tmuxUnavailable || s.tmuxUsed || s.dial != nil) {
			sessions = append(sessions, tab)
		}
	}
	return sessions
}

func (a *App) confirmSSHClose(id string, paneOnly bool) bool {
	if a.sshClose != nil {
		return true
	}
	if len(a.persistentSessionsToClose(id, paneOnly)) == 0 {
		return false
	}
	a.sshClose = &sshCloseDialog{id: id, paneOnly: paneOnly}
	a.refresh()
	return true
}

func (a *App) finishSSHClose(dialog *sshCloseDialog) {
	a.sshClose = nil
	if dialog.paneOnly {
		a.closeTerminalPane(dialog.id)
	} else {
		a.closeSession(dialog.id)
	}
}

type tmuxCleanup struct {
	id, name string
	session  *sshSession
	route    []domain.Host
	dialDone <-chan struct{}
}

func (a *App) cleanSSHClose(dialog *sshCloseDialog) {
	tabs := a.persistentSessionsToClose(dialog.id, dialog.paneOnly)
	cleanups := make([]tmuxCleanup, 0, len(tabs))
	for _, tab := range tabs {
		s := a.sshSessions[tab.ID]
		s.cleaningTmux = true
		cleanup := tmuxCleanup{id: tab.ID, name: s.tmux, session: s, route: s.route}
		if s.dial != nil {
			cleanup.dialDone = s.dial.done
			a.stopSSHReconnect(tab.ID, s)
		}
		cleanups = append(cleanups, cleanup)
	}
	knownHosts, verify := a.knownHostsPath, a.Settings.VerifyHostKeys
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	dialog.cancel, dialog.failed = cancel, ""
	go func() {
		defer cancel()
		failed := ""
		var cleaned []tmuxCleanup
		for _, cleanup := range cleanups {
			if cleanup.dialDone != nil {
				select {
				case <-cleanup.dialDone:
				case <-ctx.Done():
				}
			}
			if err := sshTransport.KillTmuxSession(ctx, cleanup.route, knownHosts, verify, cleanup.name); err != nil {
				failed = cleanup.name
				break
			}
			cleaned = append(cleaned, cleanup)
		}
		a.update(func() {
			if a.sshClose != dialog {
				return
			}
			for _, cleanup := range cleanups {
				cleanup.session.cleaningTmux = false
			}
			for _, cleanup := range cleaned {
				a.forgetPersistentSSH(cleanup.name)
				cleanup.session.tmux = ""
				for i := range a.Sessions {
					if a.Sessions[i].ID == cleanup.id {
						a.Sessions[i].SSHSessionName = ""
						break
					}
				}
			}
			dialog.cancel, dialog.failed = nil, failed
			if failed == "" {
				a.finishSSHClose(dialog)
			} else if len(cleaned) > 0 {
				_ = a.persist()
			}
		})
	}()
}

func (a *App) sshCloseView(c *ui.Context) {
	dialog := a.sshClose
	if dialog == nil {
		return
	}
	open := true
	busy := dialog.cancel != nil
	title := a.T("Close persistent SSH session?")
	ui.Modal(c.Key("ssh-persistent-close"), &open, func() {
		ui.Column(c).Width(420).Gap(10).Children(func() {
			ui.Text(c, title).FontSize(20).Bold()
			ui.Text(c, a.T("Ending these tmux sessions may stop tasks running inside them. Keeping them leaves the tasks on the remote host.")).
				FontSize(13)
			ui.Scroll(c).MaxHeight(100).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					for _, tab := range a.persistentSessionsToClose(dialog.id, dialog.paneOnly) {
						ui.Text(c.Key(tab.ID), tab.SSHSessionName).FontSize(12)
					}
				})
			})
			if busy {
				ui.Text(c, a.T("Ending remote tmux sessions…")).FontSize(12)
			} else if dialog.failed != "" {
				ui.Text(c, a.T("Could not confirm cleanup of %s. Retry or keep the remote session.", dialog.failed)).
					FontSize(12).TextColor(c.Theme().Danger)
			}
			height := float32(32)
			if a.mobile != nil {
				height = 44
			}
			if ui.Button(c, a.T("End remote session")).FillWidth().Height(height).Disabled(busy).Clicked() && open {
				a.cleanSSHClose(dialog)
			}
			if ui.Button(c, a.T("Keep remote session")).FillWidth().Height(height).Disabled(busy).Clicked() && open {
				a.finishSSHClose(dialog)
			}
			if ui.Button(c, a.T("Cancel")).FillWidth().Height(height).Disabled(busy).Clicked() && open {
				a.sshClose = nil
			}
		})
	}).Label(title)
	if !open && !busy {
		a.sshClose = nil
	}
}

func (a *App) persistentSSHBadge(c *ui.Context, id string) {
	if a.isPersistentSSHSession(id) {
		ui.Badge(c, a.T("Persistent"))
	}
}

func (a *App) isPersistentSSHSession(id string) bool {
	s := a.sshSessions[id]
	return s != nil && s.tmux != "" && !s.tmuxUnavailable
}
