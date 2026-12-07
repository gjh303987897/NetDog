package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/i18n"
)

const (
	notificationInfo    = "info"
	notificationSuccess = "success"
	notificationWarning = "warning"
	notificationError   = "error"
	notificationTimeout = 3 * time.Second
	notificationSlide   = 240 * time.Millisecond
)

// The source state can outlive its toast. Remember what was shown so that
// dismissing or timing out a toast does not bring it back on the next frame.
type notificationState struct {
	content notificationContent
	handle  ui.Handle
	life    *notificationLife
}

type notificationContent struct {
	title, description, kind, action string
	revision                         any
}

type notificationLife struct {
	handle   *ui.Handle
	deadline time.Time
	closed   bool
}

func presentNotification(c *ui.Context, toast ui.Toast, revision any) {
	state := ui.Local(c.Root(), "netdog.notification."+toast.ID, func() notificationState { return notificationState{} })
	if toast.Title == "" {
		if state.life != nil && !state.life.closed {
			c.CloseToast(toast.ID)
		}
		state.content = notificationContent{}
		state.life = nil
		return
	}
	next := notificationContent{title: toast.Title, description: toast.Description, kind: toast.Type, action: toast.Action, revision: revision}
	if state.content == next {
		if life := state.life; life != nil && !life.closed {
			if left := life.deadline.Sub(c.Now()); left > 0 {
				c.After(left)
			} else {
				c.CloseToast(toast.ID)
			}
		}
		return
	}
	life := &notificationLife{handle: &state.handle, deadline: c.Now().Add(notificationTimeout)}
	state.content, state.life = next, life
	// MyGo's own timeout pauses on hover and keyboard focus. Keep its
	// accessible controls and close this toast at the window's deadline.
	toast.Timeout = -1
	toast.Data = life
	toast.OnClose = func() { life.closed = true }
	c.AddToast(toast)
	c.After(notificationTimeout)
}

func (a *App) setNotice(kind string, message i18n.Message) {
	a.notice = message
	a.noticeKind = kind
	a.noticeRevision++
}

func (a *App) notificationView(c *ui.Context, bottomNavigationHeight float32) {
	locale := a.Locale()
	show := func(id, title, kind string, revision any) {
		presentNotification(c, ui.Toast{ID: id, Title: title, Type: kind}, revision)
	}
	show("app", a.notice.Text(locale), a.noticeKind, a.noticeRevision)
	show("connection-groups", a.groupNotice.Text(locale), notificationError, nil)
	show("database-workspace", a.database.notice.Text(locale), notificationError, nil)
	show("proxmox-workspace", a.proxmox.notice.Text(locale), notificationError, nil)
	show("sftp-success", a.sftpNotice, notificationSuccess, nil)
	show("sftp-error", a.T(a.sftpError), notificationError, nil)

	saveToast := ui.Toast{ID: "save", Type: notificationError}
	if a.saveErr != nil {
		saveToast.Title = a.T("State not saved")
		saveToast.Description = a.T(a.saveErr.Error())
	}
	presentNotification(c, saveToast, nil)
	message := ""
	if a.recent.saveFailed {
		message = a.T("Could not save recent connections.")
	}
	show("recent-save", message, notificationError, nil)
	message = ""
	if err := a.transferSaveError(); err != "" {
		message = a.T("Could not save transfer tasks: %s", err)
	}
	show("transfer-save", message, notificationError, nil)
	if a.mobile != nil {
		show("startup", a.T(a.mobile.startupError), notificationError, nil)
	}

	syncMessage, syncKind, syncRevision := a.syncNotification()
	show("sync", syncMessage, syncKind, syncRevision)
	updateMessage, updateKind, updateRevision := a.updateNotification()
	show("update", updateMessage, updateKind, updateRevision)

	message, kind := "", notificationSuccess
	if a.hostEditor && !a.hostTesting {
		message = a.hostTestStatus.Text(locale)
		if a.hostTestFailed {
			kind = notificationError
		}
	}
	show("host-test", message, kind, a.hostTestRevision)

	message, kind = "", notificationInfo
	if s := a.database.sessions[a.Active]; s != nil && s.client != nil && s.rowEdit == nil {
		message = s.notice.Text(locale)
		if s.failed {
			kind = notificationError
		}
	}
	show("database-session", message, kind, a.Active)
	message = ""
	if s := a.proxmox.sessions[a.Active]; s != nil && s.client != nil {
		message = s.notice.Text(locale)
	}
	show("proxmox-session", message, notificationError, a.Active)
	message = ""
	if tab, ok := a.session(a.Active); ok && tab.Status == domain.SessionConnected {
		if s := a.sshSessions[tab.ID]; s != nil && s.tmuxUnavailable {
			message = a.T("tmux was not found on this host. This terminal is using regular SSH.")
		}
	}
	show("ssh-tmux-fallback", message, notificationWarning, a.Active)
	a.paneLimitNotification(c)
	a.notificationViewport(c, bottomNavigationHeight)
}

func (a *App) visiblePaneLimit() *paneLimitNotice {
	notice := a.paneLimit
	if notice == nil || a.Section != SectionHosts || a.hostEditor || a.sftpOpen || notice.root != a.workspaceRoot(a.Active) {
		return nil
	}
	return notice
}

func (a *App) paneLimitNotification(c *ui.Context) {
	notice := a.visiblePaneLimit()
	toast := ui.Toast{ID: "pane-limit", Type: notificationWarning}
	if notice != nil {
		toast.Title = notice.message.Text(a.Locale())
		if session, ok := a.session(notice.session); ok {
			if _, found := a.hostForSession(session); found {
				toast.Action = a.T("Open in new tab")
				toast.OnAction = func() {
					if a.visiblePaneLimit() != notice {
						return
					}
					if session, ok := a.session(notice.session); ok {
						if host, found := a.hostForSession(session); found {
							a.OpenHost(host)
						}
					}
				}
			}
		}
	}
	presentNotification(c, toast, notice)
}

func (a *App) notificationViewport(c *ui.Context, bottomNavigationHeight float32) {
	width, height := c.Size()
	top, right, bottom, left := c.SafeArea()
	margin, controlSize := float32(18), float32(30)
	if a.mobile != nil {
		margin, controlSize = 12, 44
	}
	cardWidth := min(388, max(0, width-left-right-2*margin))
	motion := !c.Preferences().ReduceMotion
	var shown []ui.Toast
	ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		viewport.AlignItems(ui.End).Gap(9).
			Padding(top+margin, right+margin, bottom+bottomNavigationHeight+margin, left+margin)
		for _, toast := range toasts {
			parts := ui.ToastBase(c, toast)
			card := parts.Root.Width(cardWidth).Shrink(0).Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.25))
			if life, ok := toast.Data.(*notificationLife); ok {
				card.Bind(life.handle)
			}
			if motion {
				card.Transition(ui.ElementTransition{
					Position: true, Duration: notificationSlide, Ease: ui.EaseOut,
					Enter: &ui.Motion{X: cardWidth + right + margin + 24, Opacity: 1},
				})
			}
			a.notificationCard(c, card, toast, controlSize, parts.CloseButton, parts.ActionButton)
		}
		shown = toasts
	})
	a.notificationExits(c, shown, width, height, controlSize, motion)
}

func (a *App) notificationCard(c *ui.Context, card ui.Element, toast ui.Toast, controlSize float32, closeButton, actionButton func() ui.Element) {
	theme := c.Theme()
	accent := theme.Accent
	var icon *ui.SVG
	switch toast.Type {
	case notificationSuccess:
		accent, icon = theme.Success, iconCheck
	case notificationWarning:
		accent, icon = theme.Warning, iconAlert
	case notificationError:
		accent, icon = theme.Danger, iconAlert
	}
	border := theme.Border.Mix(accent, 0.22)
	if c.Preferences().HighContrast {
		border = theme.Border
	}
	card.Column().Padding(10, 12).Gap(7).Radius(14).
		Background(theme.Surface.Mix(theme.Background, 0.25)).Border(1, border)
	card.Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Start).Children(func() {
			ui.Box(c).Width(30).Height(30).Shrink(0).Radius(9).Center().Background(accent.Alpha(0.14)).Children(func() {
				if icon != nil {
					ui.Icon(c, icon).FontSize(16).TextColor(accent).Role(ui.RoleNone)
				} else {
					ui.Box(c).Size(15, 15).Radius(8).Border(1.4, accent).Center().Role(ui.RoleNone).Children(func() {
						ui.Text(c, "i").FontSize(10).Bold().TextColor(accent).Role(ui.RoleNone)
					})
				}
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).PaddingY(5).Children(func() {
				ui.Text(c, toast.Title).FontSize(13).FontWeight(600).MaxLines(4)
				if toast.Description != "" {
					ui.Text(c, toast.Description).FontSize(12).TextColor(theme.TextMuted).MaxLines(3)
				}
			})
			var close ui.Element
			if closeButton == nil {
				close = ui.Box(c)
			} else {
				close = closeButton().Label(a.T("Dismiss notification")).Tooltip(a.T("Dismiss notification")).KeepFocus()
			}
			close.Width(controlSize).Height(controlSize).Shrink(0).Radius(8).Center()
			if close.Hovered() || close.Pressed() {
				close.Background(theme.SurfaceHover)
			}
			close.Children(func() { ui.Icon(c, iconClose).FontSize(16).TextColor(theme.TextMuted).Role(ui.RoleNone) })
		})
		if toast.Action != "" {
			var button ui.Element
			if actionButton == nil {
				button = ui.Box(c)
			} else {
				button = actionButton().KeepFocus()
			}
			button.AlignSelf(ui.End).PaddingX(12).Height(controlSize).Radius(8).Center().
				Background(accent.Alpha(0.13)).TextColor(theme.Text)
			if button.Hovered() || button.Pressed() {
				button.Background(accent.Alpha(0.23))
			}
			button.Children(func() { ui.Text(c, toast.Action).FontSize(12).FontWeight(600) })
		}
	})
}
