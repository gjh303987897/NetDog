package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/theme"
	sshTransport "netdog/internal/transport/ssh"
)

func (a *App) managementListEmpty(c *ui.Context, query, message string) {
	if strings.TrimSpace(query) != "" {
		message = "No matching results."
	}
	a.serviceEmptyState(c, message)
}

func (a *App) keychainPage(c *ui.Context, colors theme.Palette) {
	if a.keyEditor {
		a.keyEditorView(c, colors)
		return
	}
	a.connectionListPage(c.Key("keychain-page"), colors, "Keychain", "Saved keys", "Search keys", &a.keyQuery,
		func(c *ui.Context, height float32) {
			if a.mobile != nil {
				a.connectionBackButton(c.Key("back"), height, func() { a.showMobilePage(mobileSettings) })
			}
			label := a.T("Add key")
			if connectionToolbarButton(c.Key("add-key"), iconPlus, label, label, height).Clicked() {
				a.AddKey()
				c.Invalidate()
			}
		}, func(c *ui.Context) {
			var keys []domain.SSHKey
			for _, key := range a.Keys {
				if key.Matches(a.keyQuery) {
					keys = append(keys, key)
				}
			}
			if len(keys) == 0 {
				a.managementListEmpty(c, a.keyQuery, "No saved keys.")
			}
			connectionCards(c, keys, func(c *ui.Context, key domain.SSHKey) {
				a.keyCard(c.Key(key.ID), colors, key)
			})
		})
}

func (a *App) keyCard(c *ui.Context, colors theme.Palette, key domain.SSHKey) {
	algorithm, fingerprint := key.PublicKeyDetails()
	details := a.T("No public key fingerprint")
	if algorithm != "" {
		details = algorithm + " · " + fingerprint
	}
	edit := func() { a.EditKey(key.ID) }
	connectionCardSlot(c).Children(func() {
		content := connectionCardContent{
			name: key.DisplayName(), address: details, status: a.keyPassphraseStatus(key),
			badge: func() { connectionIconBadge(c, iconKeychain, c.Theme().Accent) },
		}
		a.connectionCard(c, colors, content, true, false, a.T("Options for %s", key.DisplayName()), func(m *ui.Menu) {
			if m.Item(a.T("Copy public key")).Disabled(algorithm == "").Chosen() {
				c.WriteClipboard(key.PublicKey)
			}
			if a.canViewPrivateKey(key) && m.Item(a.T("View private key")).Chosen() {
				a.beginPrivateKeyView(key)
			}
			if m.Item(a.T("Edit")).Chosen() {
				edit()
			}
			if m.Item(a.T("Delete %s", key.DisplayName())).Chosen() {
				a.DeleteKey(key.ID)
			}
		}, edit)
	})
}

func (a *App) snippetsPage(c *ui.Context, colors theme.Palette) {
	a.connectionListPage(c.Key("snippets-page"), colors, "Snippets", "Saved snippets", "Search snippets", &a.snippetQuery,
		func(c *ui.Context, height float32) {
			label := a.T("Add snippet")
			if connectionToolbarButton(c.Key("add-snippet"), iconPlus, label, label, height).Clicked() {
				a.AddSnippet()
				c.Invalidate()
			}
		}, func(c *ui.Context) {
			var snippets []domain.Snippet
			for _, snippet := range a.Snippets {
				if snippet.Matches(a.snippetQuery) {
					snippets = append(snippets, snippet)
				}
			}
			if len(snippets) == 0 {
				a.managementListEmpty(c, a.snippetQuery, "No saved snippets.")
			}
			connectionCards(c, snippets, func(c *ui.Context, snippet domain.Snippet) {
				c = c.Key(snippet.ID)
				connectionCardSlot(c).Children(func() {
					content := connectionCardContent{
						name: snippet.DisplayName(), address: snippet.Command,
						badge: func() { connectionIconBadge(c, iconSnippets, connectionDesktopTint) },
					}
					a.connectionCard(c, colors, content, true, false, a.T("Options for %s", snippet.DisplayName()), func(m *ui.Menu) {
						if m.Item(a.T("Run")).Disabled(a.terminals[a.Active] == nil).Chosen() {
							a.RunSnippet(snippet.ID)
						}
						if m.Item(a.T("Delete %s", snippet.DisplayName())).Chosen() {
							a.DeleteSnippet(snippet.ID)
						}
					}, nil)
				})
			})
		})
}

func (a *App) portForwardsPage(c *ui.Context, colors theme.Palette) {
	if a.portEditor {
		a.portEditorView(c, colors)
		return
	}
	a.connectionListPage(c.Key("port-forwards-page"), colors, "Port Forwarding", "Saved port forwards", "Search port forwards", &a.portQuery,
		func(c *ui.Context, height float32) {
			label := a.T("Add forward")
			if connectionToolbarButton(c.Key("add-forward"), iconPlus, label, label, height).Clicked() {
				a.AddPortForward()
				c.Invalidate()
			}
		}, func(c *ui.Context) {
			query := strings.ToLower(strings.TrimSpace(a.portQuery))
			var forwards []domain.PortForward
			for _, forward := range a.Ports {
				if forward.Matches(query) || strings.Contains(strings.ToLower(forward.Address()), query) ||
					strings.Contains(strings.ToLower(a.portForwardHostLabel(forward.HostID)), query) {
					forwards = append(forwards, forward)
				}
			}
			if len(forwards) == 0 {
				a.managementListEmpty(c, a.portQuery, "No saved port forwards.")
			}
			connectionCards(c, forwards, func(c *ui.Context, forward domain.PortForward) {
				a.portForwardCard(c.Key(forward.ID), colors, forward)
			})
		})
}

func (a *App) portForwardCard(c *ui.Context, colors theme.Palette, forward domain.PortForward) {
	stats := a.portStats(forward.ID)
	status, color := stats.status, c.Theme().TextMuted
	switch {
	case stats.running:
		color = c.Theme().Success
	case stats.failed:
		color = c.Theme().Danger
	case status == "":
		status = a.T("Stopped")
	}
	if stats.running {
		// Read the atomic byte counters on the visible page at a fixed rate.
		c.After(time.Second)
	}
	edit := func() { a.EditPortForward(forward.ID) }
	connectionCardSlot(c).Children(func() {
		content := connectionCardContent{
			name: forward.Label,
			address: a.T("Local listener: %s", forward.ListenAddress()) + "\n" +
				a.T("Remote target: %s", forward.DestinationAddress()),
			metadata: a.portForwardHostLabel(forward.HostID),
			status:   status, statusColor: color, wrapAddress: true,
			badge:  func() { connectionIconBadge(c, iconPorts, connectionDatabaseTint) },
			footer: func() { a.portForwardMetrics(c.Key("metrics"), stats) },
		}
		a.connectionCard(c, colors, content, true, false, a.T("Options for %s", forward.Label), func(m *ui.Menu) {
			if stats.running || stats.connecting {
				if m.Item(a.T("Stop")).Chosen() {
					a.StopPortForward(forward.ID)
				}
			} else if m.Item(a.T("Start")).Chosen() {
				a.StartPortForward(forward.ID)
			}
			if m.Item(a.T("Edit")).Chosen() {
				edit()
			}
			if m.Item(a.T("Delete %s", forward.Label)).Chosen() {
				a.DeletePortForward(forward.ID)
			}
		}, edit)
	})
}

func (a *App) portForwardMetrics(c *ui.Context, stats portStats) {
	if !stats.running && !stats.hasTraffic {
		return
	}
	t := c.Theme()
	ui.Column(c).FillWidth().MinWidth(0).Gap(4).Margin(3, 0, 0, 0).Children(func() {
		ui.Divider(c).Background(t.Border)
		if stats.running {
			text := a.T("Measuring SSH latency")
			switch stats.latency.State {
			case sshTransport.LatencyMeasured:
				text = a.T("SSH latency: %s", a.sshLatencyValue(stats.latency.RTT))
			case sshTransport.LatencyUnavailable:
				text = a.T("SSH latency unavailable")
			}
			ui.Text(c, text).FontSize(11).TextColor(t.TextMuted).MinWidth(0)
		}
		if stats.hasTraffic {
			label := "Forwarded traffic"
			if !stats.running {
				label = "Last run traffic"
			}
			ui.Text(c, a.T(label)).FontSize(11).FontWeight(600)
			ui.Text(c, a.T("Received %s · Sent %s", formatBytes(stats.received), formatBytes(stats.sent))).
				FontSize(11).TextColor(t.TextMuted).MinWidth(0)
		}
	})
}
