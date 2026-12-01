package app

import (
	"netdog/internal/domain"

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
	if tab.Status == domain.SessionConnected {
		if s.tmuxUnavailable {
			ui.Text(c.Key("ssh-tmux-fallback"), a.T("tmux was not found on this host. This terminal is using regular SSH.")).
				FontSize(12).TextColor(c.Theme().TextMuted).Padding(4, 10).FillWidth()
		}
		return
	}
	cancel := tab.Status == domain.SessionReconnecting && (s.dial != nil || s.waitingForKey)
	retry := tab.Status == domain.SessionClosed && s.dial == nil &&
		(!s.message.Empty() || tab.Error != "" || s.tmux != "")
	if !cancel && !retry {
		return
	}
	ui.Column(c.Key("ssh-reconnect-status")).FillWidth().Padding(4, 10).Gap(4).Children(func() {
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
			status := a.sessionStatusLabel(tab)
			if !s.message.Empty() {
				status = s.message.Text(a.Locale())
			}
			ui.Text(c, status).Grow(1).Basis(150).MinWidth(0).FontSize(12)
			height := float32(28)
			if a.mobile != nil {
				height = 44
			}
			if cancel {
				if ui.Button(c, a.T("Cancel reconnection")).Height(height).Shrink(0).Clicked() {
					a.stopSSHReconnect(tab.ID, s)
				}
			}
			if s.waitingForKey {
				if ui.PrimaryButton(c, a.T("Unlock and reconnect")).Height(height).Shrink(0).Clicked() {
					a.dialSSHSession(tab.ID, s, false)
				}
			} else if retry && ui.Button(c, a.T("Retry SSH")).Height(height).Shrink(0).Clicked() {
				a.dialSSHSession(tab.ID, s, false)
			}
		})
		if tab.Error != "" {
			ui.Text(c, a.T(tab.Error)).FontSize(12).TextColor(c.Theme().Danger).Selectable()
		}
	})
}
