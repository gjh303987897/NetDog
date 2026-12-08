package app

import (
	"netdog/internal/domain"
	"time"

	"github.com/egoist/mygo/ui"
)

func (a *App) sshReconnectSettings(c *ui.Context) {
	settings := a.Settings
	ui.Row(c.Key("ssh-reconnect")).Gap(10).AlignItems(ui.Center).Children(func() {
		label := a.T("Reconnect SSH after network drops")
		if ui.Switch(c, &settings.SSHAutoReconnect).Label(label).Changed() {
			if a.saveSSHReconnectSettings(settings) && !settings.SSHAutoReconnect {
				for _, tab := range a.Sessions {
					if s := a.sshSessions[tab.ID]; tab.Status == domain.SessionReconnecting && s != nil && (s.dial != nil || s.waitingForKey) {
						a.stopSSHReconnect(tab.ID, s)
					}
				}
			}
		}
		ui.Text(c, label).Grow(1).MinWidth(0)
	})
	attempts, seconds := a.Settings.SSHReconnectLimits()
	ui.Column(c.Key("ssh-reconnect-limits")).Gap(6).Children(func() {
		for _, setting := range []struct {
			label string
			value int
			max   int
			field *int
		}{
			{"Maximum SSH retry attempts", attempts, domain.MaxSSHReconnectAttempts, &settings.SSHReconnectAttempts},
			{"Maximum SSH wait (seconds)", seconds, domain.MaxSSHReconnectSeconds, &settings.SSHReconnectSeconds},
		} {
			ui.Row(c.Key(setting.label)).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				label := a.T(setting.label)
				ui.Text(c, label).Grow(1).MinWidth(0)
				value := float64(setting.value)
				if ui.NumberInput(c, &value, 1, float64(setting.max), 1).Label(label).
					Width(100).Shrink(0).Disabled(!a.Settings.SSHAutoReconnect).Changed() {
					*setting.field = int(value)
					a.saveSSHReconnectSettings(settings)
				}
			})
		}
	})
}

func (a *App) saveSSHReconnectSettings(settings domain.Settings) bool {
	previous := a.Settings
	a.Settings = settings
	if a.persist() != nil {
		a.Settings = previous
		return false
	}
	return true
}

func (a *App) sshReconnectStatus(c *ui.Context, tab domain.Session) {
	s := a.sshSessions[tab.ID]
	if s == nil {
		return
	}
	const hold = 650 * time.Millisecond
	const fade = 140 * time.Millisecond
	elapsed := c.Now().Sub(s.restoredAt)
	visibleFor := hold
	if motionEnabled(c) {
		visibleFor += fade
	}
	restored := tab.Status == domain.SessionConnected && !s.restoredAt.IsZero() && elapsed < visibleFor
	cancel := tab.Status == domain.SessionReconnecting && (s.dial != nil || s.waitingForKey)
	dialing := tab.Status == domain.SessionConnecting && s.pty != nil && s.dial != nil
	retry := tab.Status == domain.SessionClosed && s.dial == nil &&
		(!s.message.Empty() || tab.Error != "" || s.tmux != "")
	if !restored && !cancel && !retry && !dialing {
		return
	}
	anchor := ui.Row(c.Key("ssh-reconnect-anchor").Key(tab.ID)).Absolute().Left(8).Right(8).Bottom(8).ZIndex(2).Justify(ui.End).PassThrough()
	anchor.Children(func() {
		panel := ui.Column(c.Key("ssh-reconnect-status")).MaxWidth(460).MaxWidthPercent(100).MinWidth(0).
			Padding(6, 10).Gap(4).Radius(8).Background(c.Theme().Background).Border(1, c.Theme().Border)
		if restored {
			panel.PassThrough().IgnoreInput(true)
			if elapsed < hold {
				c.After(hold - elapsed)
			} else {
				panel.Opacity(1 - ui.EaseOut(float32(elapsed-hold)/float32(fade)))
				c.AnimationFrame()
			}
			panel.Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, iconCheck).Size(14, 14).TextColor(c.Theme().Success).AccessHidden(true)
					ui.Text(c, a.T("SSH connection restored")).FontSize(12)
				})
			})
			return
		}
		if !cancel && !retry {
			panel.PassThrough()
		}
		introPose(c, panel, ui.Pose{Y: 4, Fade: .25}, fade)
		panel.Children(func() {
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
				status := a.sessionStatusLabel(tab)
				if !s.message.Empty() {
					status = s.message.Text(a.Locale())
				}
				if s.dial != nil && !s.retryAt.IsZero() {
					remaining := s.retryAt.Sub(c.Now())
					if remaining > 0 {
						seconds := 1 + int((remaining-1)/time.Second)
						status = a.T("SSH retry %d/%d in %d s", s.retryAttempt, s.retryLimit, seconds)
						c.After(remaining - time.Duration(seconds-1)*time.Second)
					}
				}
				ui.Text(c, status).Grow(1).Basis(150).MinWidth(0).FontSize(12)
				height := float32(28)
				if a.mobile != nil {
					height = 44
				}
				if cancel {
					if ui.Button(c, a.T("Cancel reconnection")).Height(height).Shrink(0).KeepFocus().Clicked() {
						a.stopSSHReconnect(tab.ID, s)
					}
				}
				if s.waitingForKey {
					if ui.PrimaryButton(c, a.T("Unlock and reconnect")).Height(height).Shrink(0).KeepFocus().Clicked() {
						a.dialSSHSession(tab.ID, s, false)
					}
				} else if retry && ui.Button(c, a.T("Retry SSH")).Height(height).Shrink(0).KeepFocus().Clicked() {
					a.dialSSHSession(tab.ID, s, false)
				}
			})
			if tab.Error != "" {
				ui.Text(c, a.T(tab.Error)).FontSize(12).TextColor(c.Theme().Danger).Selectable()
			}
		})
	})
}
