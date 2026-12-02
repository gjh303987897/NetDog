package app

import (
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/brand"
	"netdog/internal/domain"
	"netdog/internal/i18n"
	"netdog/internal/theme"
)

const sidebarWidth float32 = 268

func (a *App) shell(c *ui.Context) {
	a.ApplyAppearance()
	dark := c.Theme().Dark
	switch a.Settings.ThemeMode {
	case domain.ThemeLight:
		dark = false
	case domain.ThemeDark:
		dark = true
	}
	a.Dark = dark
	appTheme, colors := a.appearanceWithPreferences(dark, c.Preferences())
	c.SetTheme(appTheme)
	// Paint the canvas around floating navigation. AppKit glass is below
	// this surface and gets its backing from WindowOptions.
	c.Root().Background(appTheme.Background)
	a.syncWindowButtonsTheme(dark)

	ui.Column(c).Fill().Children(func() {
		if a.desktopImmersive() {
			if session, ok := a.session(a.Active); ok {
				a.remoteDesktopView(c, session)
				return
			}
		}
		a.integratedHeader(c, colors)
		a.workspace(c, colors)
	})
}

func (a *App) workspace(c *ui.Context, colors theme.Palette) {
	ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
		session, active := a.session(a.Active)
		inTerminal := active && session.Kind == "" && session.Desktop == "" && a.Section == SectionHosts && !a.hostEditor && !a.sftpOpen
		if !inTerminal {
			a.terminalFullNavigation = false
		}
		sidebarHidden := a.Settings.SidebarHidden
		if !sidebarHidden {
			a.sidebar(c, colors, inTerminal)
			if !a.glassAppearance() {
				ui.Divider(c).Background(colors.SidebarLine)
			}
		}
		// Keep the content identity and keyboard focus when navigation is
		// removed or restored before it in the layout.
		content := ui.Column(c.Key("workspace-content")).Grow(1).Background(colors.Panel)
		previousSidebarHidden := ui.Local(content, "sidebar-hidden", func() bool { return sidebarHidden })
		if *previousSidebarHidden != sidebarHidden {
			// Resize terminal panes immediately when the workspace width changes.
			c.DisableAnimations()
			*previousSidebarHidden = sidebarHidden
		}
		if a.glassAppearance() {
			content.Margin(6, 10, 10, 10).Radius(18).Clip()
			if c.Preferences().HighContrast {
				content.Border(1, c.Theme().Border)
			}
		}
		content.Children(func() {
			a.workspaceFeedback(c)
			body := ui.Box(c.Key("workspace-body")).Grow(1)
			// Keep this measurement across pages, so entering a terminal
			// doesn't interrupt the sidebar animation with a size correction.
			size := a.measurePaneViewport(c, body)
			body.Children(func() {
				section := a.Section
				if section == SectionHosts {
					section = ""
					if !a.hostEditor && !a.sftpOpen && len(a.Sessions) == 0 {
						section = SectionKnownHosts
					}
				}
				navigationPage(c, body, section, true, func() {
					switch {
					case a.Section != SectionHosts:
						a.sectionPage(c, colors)
					case a.hostEditor:
						a.hostEditorView(c, colors)
					case a.sftpOpen:
						a.sftpView(c, colors)
					case len(a.Sessions) == 0:
						a.knownHostsPage(c, colors)
					default:
						surface := ui.Column(c.Key("terminal-surface")).Fill()
						surface.Children(func() { a.terminalWorkspace(c, colors, size) })
					}
				})
			})
		})
	})
}

func (a *App) workspaceFeedback(c *ui.Context) {
	if a.saveErr == nil && a.notice.Empty() {
		return
	}
	ui.Row(c.Key("workspace-feedback")).FillWidth().Padding(4, 10).Gap(8).
		Background(c.Theme().Surface).AlignItems(ui.Center).Children(func() {
		if a.saveErr != nil {
			ui.Text(c, a.T("State not saved")).FontSize(11).TextColor(c.Theme().Danger).Tooltip(a.saveErr.Error())
		}
		if !a.notice.Empty() {
			ui.Text(c, a.notice.Text(a.Locale())).Grow(1).FontSize(11).TextColor(c.Theme().TextMuted)
			if ui.Button(c, a.T("Dismiss")).KeepFocus().Clicked() {
				a.notice = i18n.Message{}
			}
		}
	})
}

func (a *App) terminalWorkspace(c *ui.Context, colors theme.Palette, size paneSize) {
	box := ui.Box(c.Key("terminal-workspace")).Fill().Clip()
	a.terminalShortcuts(c, box)
	rootID := a.workspaceRoot(a.Active)
	box.Children(func() {
		if root := a.splitTrees[rootID]; root != nil {
			a.paneView(c, measurePane(root, a.paneMinimum), size, colors)
		} else {
			a.activeTerminal(c, colors)
		}
		a.paneLimitFeedback(c, rootID)
	})
}

func (a *App) paneLimitFeedback(c *ui.Context, rootID string) {
	notice := a.paneLimit
	if notice.root != rootID || notice.message.Empty() {
		return
	}
	ui.Row(c.Key("pane-limit")).Absolute().Left(0).Right(0).Bottom(0).ZIndex(3).
		Padding(6, 10).Gap(8).AlignItems(ui.Center).Background(c.Theme().Surface).Children(func() {
		ui.Text(c, notice.message.Text(a.Locale())).Grow(1).MinWidth(0).FontSize(11).TextColor(c.Theme().TextMuted)
		if session, ok := a.session(notice.session); ok {
			if host, found := a.hostForSession(session); found &&
				ui.Button(c, a.T("Open in new tab")).KeepFocus().Clicked() {
				a.OpenHost(host)
				c.Invalidate()
			}
		}
		if ui.Button(c, a.T("Dismiss")).KeepFocus().Clicked() {
			a.paneLimit = paneLimitNotice{}
			c.Invalidate()
		}
	})
}

func (a *App) sectionPage(c *ui.Context, colors theme.Palette) {
	switch a.Section {
	case SectionServices:
		a.servicesPage(c, colors)
	case SectionDatabase:
		a.databaseView(c, colors, false)
	case SectionProxmox:
		a.proxmoxView(c, colors, false)
	case SectionPersistentSSH:
		a.persistentSSHView(c, false)
	case SectionSettings:
		a.settingsPage(c, colors)
	case SectionKeychain:
		a.keychainPage(c, colors)
	case SectionSnippets:
		a.snippetsPage(c, colors)
	case SectionKnownHosts:
		a.knownHostsPage(c, colors)
	case SectionVNC:
		a.vncPage(c, colors)
	case SectionPorts:
		a.portForwardsPage(c, colors)
	default:
		ui.Column(c).Fill().Background(colors.Panel).Center().Padding(48).Children(func() {
			ui.Text(c, a.T(sectionTitle(a.Section))).FontSize(22).Bold()
			ui.Text(c, a.T("Native management for this section is landing next.")).TextColor(c.Theme().TextMuted)
		})
	}
}

func (a *App) pageHeader(c *ui.Context, title, subtitle, actionLabel string, onAction func(), secondary ...func()) {
	ui.Row(c).Padding(14, 18).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Children(func() {
			ui.Text(c, a.T(title)).FontSize(22).Bold()
			if subtitle != "" {
				ui.Text(c, a.T(subtitle)).FontSize(12).TextColor(c.Theme().TextMuted)
			}
		})
		for _, draw := range secondary {
			draw()
		}
		if ui.PrimaryButton(c, a.T(actionLabel)).Clicked() {
			onAction()
		}
	})
	ui.Divider(c).Background(c.Theme().Border)
}

func (a *App) vaultRow(c *ui.Context, title, detail, deleteLabel string, del func()) {
	ui.Row(c).FillWidth().Padding(12).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Children(func() {
			ui.Text(c, title).Bold().SingleLine()
			ui.Text(c, detail).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
		})
		if ui.ButtonBase(c).Label(deleteLabel).Tooltip(a.T("Delete")).Size(26, 26).Radius(6).Children(func() {
			ui.Icon(c, iconClose).FontSize(11)
		}).Clicked() {
			del()
		}
	})
}

func (a *App) keychainPage(c *ui.Context, colors theme.Palette) {
	if a.keyEditor {
		a.keyEditorView(c, colors)
		return
	}
	ui.Column(c).Fill().Background(colors.Panel).Children(func() {
		a.pageHeader(c, "Keychain", "SSH identities and public keys.", "Add key", a.AddKey)
		ui.Scroll(c).Grow(1).Padding(16).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				for _, key := range a.Keys {
					key := key
					if key.Matches(a.Query) {
						ui.Row(c.Key("key-" + key.ID)).FillWidth().Padding(12).Gap(12).AlignItems(ui.Center).Children(func() {
							a.keySummary(c, key)
							a.copyPublicKeyButton(c, key)
							a.privateKeyViewButton(c, key)
							if ui.Button(c, a.T("Edit")).Clicked() {
								a.EditKey(key.ID)
							}
							if ui.Button(c, a.T("Delete")).Label(a.T("Delete %s", key.DisplayName())).Clicked() {
								a.DeleteKey(key.ID)
							}
						})
					}
				}
			})
		})
	})
}

func (a *App) keySummary(c *ui.Context, key domain.SSHKey) {
	algorithm, fingerprint := key.PublicKeyDetails()
	ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
		ui.Text(c, key.DisplayName()).Bold().SingleLine()
		if algorithm != "" {
			ui.Text(c, algorithm+" · "+fingerprint).FontSize(11).Selectable().TextColor(c.Theme().TextMuted)
		} else {
			ui.Text(c, a.T("No public key fingerprint")).FontSize(11).TextColor(c.Theme().TextMuted)
		}
		status := "No passphrase saved"
		if domain.EffectivePassphraseMode(key.PassphraseMode, key.Passphrase) == domain.PassphraseRemember && key.Passphrase != "" {
			status = "Passphrase saved"
		} else if a.runKeyPassphrases["key:"+key.ID].passphrase != "" {
			status = "Passphrase remembered for this run"
		}
		ui.Text(c, a.T(status)).FontSize(11).TextColor(c.Theme().TextMuted)
	})
}

func (a *App) copyPublicKeyButton(c *ui.Context, key domain.SSHKey) {
	algorithm, _ := key.PublicKeyDetails()
	if ui.Button(c, a.T("Copy public key")).Disabled(algorithm == "").Clicked() {
		c.WriteClipboard(key.PublicKey)
	}
}

func (a *App) keyEditorView(c *ui.Context, colors theme.Palette) {
	title := "Add key"
	if a.editingKey != "" {
		title = "Edit key"
	}
	ui.Column(c).Fill().Background(colors.Panel).Children(func() {
		ui.Row(c).Padding(14, 18).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T(title)).FontSize(20).Bold()
			ui.Spacer(c)
			if ui.Button(c, a.T("Cancel")).Clicked() {
				a.CancelKeyEditor()
			}
			if ui.PrimaryButton(c, a.T("Save")).Disabled(a.keyImporting).Clicked() {
				if err := a.SaveKeyEditor(); err != nil {
					a.keyErr = err.Error()
				}
			}
		})
		ui.Divider(c).Background(c.Theme().Border)
		ui.Scroll(c).Grow(1).Padding(18).Children(func() {
			ui.Column(c).MaxWidth(560).Gap(12).Children(func() {
				existing, editing := a.savedKey(a.editingKey)
				a.field(c, "Label", &a.keyDraft.Label, "Deploy key")
				if editing && !a.keyReplacing {
					a.keySummary(c, existing)
					a.privateKeyViewButton(c, existing)
					ui.Row(c).Gap(8).Children(func() {
						a.copyPublicKeyButton(c, existing)
						if ui.Button(c, a.T("Replace private key")).Clicked() {
							a.keyReplacing = true
							a.keyDraft.PublicKey = ""
							a.keyDraft.Passphrase = ""
							a.keyDraft.PassphraseMode = domain.PassphraseAlwaysAsk
							a.keyErr = ""
						}
					})
					if ui.Button(c, a.T("Delete")).Label(a.T("Delete %s", existing.DisplayName())).Clicked() {
						a.DeleteKey(existing.ID)
						return
					}
				} else {
					ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
						if ui.Button(c, a.T("Import key file")).Disabled(a.keyImporting).Clicked() {
							a.chooseKeyFile()
						}
						if a.keyFileName != "" {
							ui.Text(c, a.keyFileName).FontSize(12).TextColor(c.Theme().TextMuted).SingleLine().Shrink(1)
						}
					})
					ui.Column(c).Children(func() {
						ui.Text(c, a.T("Public key")).FontSize(12).TextColor(c.Theme().TextMuted)
						ui.TextArea(c, &a.keyDraft.PublicKey).Label(a.T("Public key")).Lines(3, 8).Font("monospace")
					})
					ui.Column(c).Children(func() {
						ui.Text(c, a.T("Private key")).FontSize(12).TextColor(c.Theme().TextMuted)
						if a.keyFileName != "" && a.keyDraft.PrivateKey != "" {
							ui.Text(c, a.T("Private key ready to save")).FontSize(12).TextColor(c.Theme().TextMuted)
							if ui.Button(c, a.T("Clear selected file")).Clicked() {
								a.keyDraft.PublicKey, a.keyDraft.PrivateKey, a.keyDraft.Passphrase = "", "", ""
								a.keyEncrypted, a.keyFileName = false, ""
							}
						} else if ui.TextArea(c, &a.keyDraft.PrivateKey).Label(a.T("Private key")).Lines(5, 12).Font("monospace").Changed() {
							a.keyEncrypted, a.keyFileName = false, ""
						}
					})
				}
				adding := !editing || a.keyReplacing
				existingEncrypted := editing && !a.keyReplacing && existing.Encryption == domain.KeyEncrypted
				if existingEncrypted || adding && (a.keyEncrypted || a.keyDraft.PrivateKey != "") {
					a.passphraseModeField(c, &a.keyDraft.PassphraseMode)
				}
				oldMode := domain.EffectivePassphraseMode(existing.PassphraseMode, existing.Passphrase)
				requirePass := existingEncrypted && a.keyDraft.PassphraseMode != oldMode && a.keyDraft.PassphraseMode == domain.PassphraseRemember
				if requirePass || adding {
					ui.Column(c).Children(func() {
						ui.Text(c, a.T("Key passphrase")).FontSize(12).TextColor(c.Theme().TextMuted)
						ui.TextInput(c, &a.keyDraft.Passphrase).Label(a.T("Key passphrase")).Password()
						ui.Text(c, a.T("For encrypted private keys, enter the file's passphrase.")).FontSize(12).TextColor(c.Theme().TextMuted)
					})
				} else if a.keyDraft.Passphrase != "" {
					a.keyDraft.Passphrase = ""
				}
				if a.keyErr != "" {
					ui.Text(c, a.T(a.keyErr)).TextColor(c.Theme().Danger)
				}
			})
		})
	})
}

func (a *App) snippetsPage(c *ui.Context, colors theme.Palette) {
	ui.Column(c).Fill().Background(colors.Panel).Children(func() {
		a.pageHeader(c, "Snippets", "Reusable commands for every host.", "Add snippet", a.AddSnippet)
		ui.Scroll(c).Grow(1).Padding(16).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				for _, snippet := range a.Snippets {
					snippet := snippet
					if snippet.Matches(a.Query) {
						ui.Row(c).FillWidth().Padding(12).Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Grow(1).Children(func() {
								ui.Text(c, snippet.DisplayName()).Bold().SingleLine()
								ui.Text(c, snippet.Command).Font("monospace").FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
							})
							if ui.Button(c, a.T("Run")).Disabled(a.terminals[a.Active] == nil).Clicked() {
								a.RunSnippet(snippet.ID)
							}
							if ui.ButtonBase(c).Label(a.T("Delete %s", snippet.DisplayName())).Tooltip(a.T("Delete")).Size(26, 26).Radius(6).Children(func() {
								ui.Icon(c, iconClose).FontSize(11)
							}).Clicked() {
								a.DeleteSnippet(snippet.ID)
							}
						})
					}
				}
			})
		})
	})
}

func (a *App) knownHostsPage(c *ui.Context, colors theme.Palette) {
	background := connectionListBackground(c, colors)
	a.connectionListPage(c.Key("known-hosts-page"), colors, "Known Hosts", "Saved host list", "Search hosts", &a.Query,
		func(c *ui.Context, height float32) {
			if a.mobile == nil {
				label := a.T("New host")
				if connectionToolbarButton(c.Key("add-host"), iconPlus, label, label, height).Clicked() {
					a.BeginNewHost()
					c.Invalidate()
				}
				label = a.T("New Local Terminal")
				if connectionToolbarButton(c.Key("local"), iconTerminal, label, label, height).Clicked() {
					a.OpenLocalTerminal()
					c.Invalidate()
				}
			} else {
				a.mobileAddHost(c.Key("add-host"), background)
			}
			a.connectionGroupButton(c.Key("groups"), SectionKnownHosts, domain.ConnectionRef{})
			a.sshConfigImportButton(c.Key("import"))
		}, func(c *ui.Context) {
			if a.mobile != nil && !a.notice.Empty() {
				ui.Text(c, a.notice.Text(a.Locale())).TextColor(c.Theme().TextMuted)
			}
			hosts := a.visibleHosts(false)
			if len(hosts) == 0 {
				a.emptySavedHosts(c)
			}
			a.groupedHostCards(c, colors, hosts, strings.TrimSpace(a.Query) != "")
		})
}

func (a *App) vncPage(c *ui.Context, colors theme.Palette) {
	if a.hostEditor {
		a.hostEditorView(c, colors)
		return
	}
	a.connectionListPage(c.Key("vnc-page"), colors, "VNC", "Saved VNC connections", "Search hosts", &a.vncQuery,
		func(c *ui.Context, height float32) {
			if a.mobile != nil {
				a.serviceBackButton(c.Key("back"), height)
			}
			label := a.T("Add VNC")
			if connectionToolbarButton(c.Key("add-vnc"), iconPlus, label, label, height).Clicked() {
				a.beginNewVNC()
				c.Invalidate()
			}
			a.connectionGroupButton(c.Key("groups"), SectionVNC, domain.ConnectionRef{})
		}, func(c *ui.Context) {
			hosts := a.visibleHosts(true)
			searching := strings.TrimSpace(a.vncQuery) != ""
			if len(hosts) == 0 {
				message := "No VNC connections saved."
				if searching {
					message = "No matching connections."
				}
				a.serviceEmptyState(c, message)
			}
			a.groupedHostCards(c, colors, hosts, searching)
		})
}

func (a *App) portForwardsPage(c *ui.Context, colors theme.Palette) {
	if a.portEditor {
		a.portEditorView(c, colors)
		return
	}
	ui.Column(c).Fill().Background(colors.Panel).Children(func() {
		a.pageHeader(c, "Port Forwarding", "Saved local SSH tunnels.", "Add forward", a.AddPortForward)
		ui.Scroll(c).Grow(1).Padding(16).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				for _, port := range a.Ports {
					port := port
					if port.Matches(a.Query) {
						running := a.PortRunning(port.ID)
						hostLabel := a.portForwardHostLabel(port.HostID)
						ui.Row(c).FillWidth().Padding(12).Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Children(func() {
								ui.Text(c, port.Label).Bold().SingleLine()
								ui.Text(c, port.Address()).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
								ui.Text(c, hostLabel).Tooltip(hostLabel).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
								if status := a.PortStatus(port.ID); status != "" {
									color := c.Theme().TextMuted
									if running {
										color = c.Theme().Success
									} else if a.PortFailed(port.ID) {
										color = c.Theme().Danger
									}
									ui.Text(c, status).FontSize(11).TextColor(color).SingleLine()
								}
							})
							if running {
								if ui.Button(c, a.T("Stop")).Clicked() {
									a.StopPortForward(port.ID)
								}
							} else if ui.Button(c, a.T("Start")).Clicked() {
								a.StartPortForward(port.ID)
							}
							if ui.Button(c, a.T("Edit")).Clicked() {
								a.EditPortForward(port.ID)
							}
							if ui.ButtonBase(c).Label(a.T("Delete %s", port.Label)).Tooltip(a.T("Delete")).Size(26, 26).Radius(6).Children(func() {
								ui.Icon(c, iconClose).FontSize(11)
							}).Clicked() {
								a.DeletePortForward(port.ID)
							}
						})
					}
				}
			})
		})
	})
}

func (a *App) portEditorView(c *ui.Context, colors theme.Palette) {
	title := "Add forward"
	if a.editingPort != "" {
		title = "Edit forward"
	}
	ui.Column(c).Fill().Background(colors.Panel).Children(func() {
		ui.Row(c).Padding(14, 18).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T(title)).FontSize(20).Bold()
			ui.Spacer(c)
			if ui.Button(c, a.T("Cancel")).Clicked() {
				a.CancelPortEditor()
			}
			if ui.PrimaryButton(c, a.T("Save")).Clicked() {
				if err := a.SavePortEditor(); err != nil {
					a.portErr = err.Error()
				}
			}
		})
		ui.Divider(c).Background(c.Theme().Border)
		ui.Scroll(c).Grow(1).Padding(18).Children(func() {
			ui.Column(c).MaxWidth(560).Gap(12).Children(func() {
				a.field(c, "Label", &a.portDraft.Label, "Database")
				ui.Column(c).Children(func() {
					ui.Text(c, a.T("SSH host")).FontSize(12).TextColor(c.Theme().TextMuted)
					options := make([]string, 0, len(a.Hosts))
					display := ""
					for _, host := range a.Hosts {
						if hasSSHService(host) {
							options = append(options, host.Label)
							if host.ID == a.portDraft.HostID {
								display = host.Label
							}
						}
					}
					selected := display
					ui.Select(c, &selected, options).Label(a.T("SSH host"))
					if selected != display {
						for _, host := range a.Hosts {
							if host.Label == selected {
								a.portDraft.HostID = host.ID
								break
							}
						}
					}
				})
				ui.Row(c).Gap(12).Children(func() {
					ui.Column(c).Width(150).Children(func() {
						ui.Text(c, a.T("Local port")).FontSize(12).TextColor(c.Theme().TextMuted)
						local := fmt.Sprint(a.portDraft.LocalPort)
						if ui.TextInput(c, &local).Label(a.T("Local port")).Changed() {
							if n, err := strconv.Atoi(strings.TrimSpace(local)); err == nil {
								a.portDraft.LocalPort = n
							}
						}
					})
					ui.Column(c).Grow(1).Children(func() {
						a.field(c, "Remote host", &a.portDraft.RemoteHost, "127.0.0.1")
					})
				})
				ui.Column(c).Width(150).Children(func() {
					ui.Text(c, a.T("Remote port")).FontSize(12).TextColor(c.Theme().TextMuted)
					remote := fmt.Sprint(a.portDraft.RemotePort)
					if ui.TextInput(c, &remote).Label(a.T("Remote port")).Changed() {
						if n, err := strconv.Atoi(strings.TrimSpace(remote)); err == nil {
							a.portDraft.RemotePort = n
						}
					}
				})
				if a.portErr != "" {
					ui.Text(c, a.T(a.portErr)).TextColor(c.Theme().Danger)
				}
			})
		})
	})
}

func (a *App) settingsPage(c *ui.Context, colors theme.Palette) {
	if a.settingsTelemetry {
		a.terminalTelemetrySettingsPage(c, colors.Panel)
		return
	}
	if a.settingsOutput {
		a.terminalOutputSettingsPage(c, colors.Panel)
		return
	}
	if a.settingsShortcuts {
		a.shortcutsPage(c, colors)
		return
	}
	ui.Scroll(c.Key("settings-scroll")).Fill().Background(colors.Panel).Children(func() {
		page := ui.Column(c).MaxWidth(680).FillWidth().Padding(28).Gap(18)
		introPose(c, page, ui.Pose{X: -8, Fade: 0.10}, settingsPageIntroDuration)
		page.Children(func() {
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.T("Settings")).FontSize(24).Bold().Grow(1)
				if ui.Button(c, a.T("Keyboard shortcuts")).Clicked() {
					a.settingsShortcuts = true
				}
			})
			ui.Text(c, a.T("Application behavior is stored in the native vault file.")).TextColor(c.Theme().TextMuted)
			ui.Divider(c).Background(c.Theme().Border)

			ui.Column(c).FillWidth().Gap(6).Children(func() {
				ui.Text(c, a.T("Language")).FontSize(13).Bold()
				language := domain.NormalizeLanguage(a.Settings.Language)
				if a.selectValue(c.Key("language-select"), &language,
					[]string{domain.LanguageSystem, domain.LanguageEnglish, domain.LanguageChinese},
					[]string{"Follow system", "English", "简体中文"}, "Interface language").Changed() {
					_ = a.SetLanguage(language)
				}
				ui.Text(c, a.T("Language changes take effect immediately.")).FontSize(11).TextColor(c.Theme().TextMuted)
			})

			ui.Column(c).FillWidth().Gap(10).Children(func() {
				ui.Row(c).FillWidth().Gap(16).AlignItems(ui.End).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
						ui.Text(c, a.T("Appearance")).FontSize(13).Bold()
						themeMode := string(a.Settings.ThemeMode)
						if a.selectValue(c, &themeMode, []string{"system", "light", "dark"},
							[]string{"System", "Light", "Dark"}, "Theme").FillWidth().MinWidth(0).Changed() {
							a.Settings.ThemeMode = domain.ThemeMode(themeMode)
							a.ApplyAppearance()
							_ = a.persist()
						}
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
						ui.Text(c, a.T("Interface style")).FontSize(13).Bold()
						style := string(domain.NormalizeUIStyle(a.Settings.UIStyle))
						if a.selectValue(c.Key("ui-style"), &style,
							[]string{"auto", "classic", "glass"},
							[]string{"Automatic", "Classic", "Liquid Glass"}, "UI style").FillWidth().MinWidth(0).Changed() {
							_ = a.SetUIStyle(domain.UIStyle(style))
						}
					})
				})
				ui.Text(c, a.T("Automatic uses Liquid Glass on supported macOS versions and Classic elsewhere.")).
					FontSize(11).TextColor(c.Theme().TextMuted)
			})
			a.colorSchemeSetting(c.Key("color-scheme"))

			ui.Text(c, a.T("Connection")).FontSize(13).Bold()
			a.settingSwitch(c, "Verify SSH host keys", &a.Settings.VerifyHostKeys)
			a.sshReconnectSettings(c)
			a.settingSwitch(c, "Confirm multi-line paste", &a.Settings.ConfirmMultiline)
			a.settingSwitch(c, "Restore sessions on launch", &a.Settings.RestoreSessions)

			ui.Text(c, a.T("File manager")).FontSize(13).Bold()
			a.fileManagerModeSetting(c)
			previewEnabled := !a.Settings.FilePreviewDisabled
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				if ui.Switch(c, &previewEnabled).Label(a.T("Enable file previews")).Changed() {
					_ = a.SetFilePreviewEnabled(previewEnabled)
				}
				ui.Text(c, a.T("Enable file previews"))
			})
			ui.Text(c, a.T("Allow full-pane previews from the file manager's preview button. Disabling closes open previews.")).
				FontSize(11).TextColor(c.Theme().TextMuted)

			ui.Text(c, a.T("Sync")).FontSize(13).Bold()
			ui.Text(c, a.T("Sync metadata through a private GitHub Gist. Credentials stay on this device.")).FontSize(11).TextColor(c.Theme().TextMuted)
			ui.Column(c).Children(func() {
				ui.Text(c, a.T("GitHub token")).FontSize(12).TextColor(c.Theme().TextMuted)
				if ui.TextInput(c, &a.Settings.SyncToken).Label(a.T("GitHub token")).Password().Changed() {
					_ = a.persist()
				}
			})
			a.field(c, "Gist ID", &a.Settings.SyncGistID, "leave empty to create one")
			a.settingSwitch(c, "Sync automatically", &a.Settings.AutoSync)
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				minutes := float64(a.Settings.SyncMinutes)
				ui.Textf(c, a.T("Interval: %.0f min"), minutes)
				if ui.Stepper(c, &minutes, 1, 1440, 5).Label(a.T("Sync interval")).Changed() {
					a.Settings.SyncMinutes = int(minutes)
					_ = a.persist()
				}
			})
			ui.Row(c).Gap(8).Children(func() {
				if ui.PrimaryButton(c, a.T("Sync now")).Disabled(a.syncing).Clicked() {
					a.SyncNow()
				}
				if ui.Button(c, a.T("Upload")).Disabled(a.syncing).Clicked() {
					a.SyncUpload()
				}
				if ui.Button(c, a.T("Download")).Disabled(a.syncing).Clicked() {
					a.SyncDownload()
				}
			})
			if status := a.SyncStatus(); status != "" {
				color := c.Theme().TextMuted
				if a.SyncFailed() {
					color = c.Theme().Danger
				}
				ui.Text(c, status).FontSize(11).TextColor(color).Selectable()
			}
			revisions := a.SyncRevisions()
			if len(revisions) > 0 {
				ui.Text(c, a.T("Recent sync revisions")).FontSize(11).TextColor(c.Theme().TextMuted)
				for i, revision := range revisions {
					if i >= 3 {
						break
					}
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, revision.Time.Local().Format("2006-01-02 15:04:05")).FontSize(11).Grow(1)
						if ui.Button(c, a.T("Restore")).Clicked() {
							a.RestoreSyncRevision(revision.Name)
						}
					})
				}
			}

			ui.Text(c, a.T("Terminal")).FontSize(13).Bold()
			size := float64(a.Settings.TerminalFontSize)
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Textf(c, a.T("Font size: %.0f"), size)
				if ui.Stepper(c, &size, 8, 32, 1).Label(a.T("Terminal font size")).Changed() {
					a.Settings.TerminalFontSize = float32(size)
					_ = a.persist()
				}
			})
			a.Settings.TerminalFontSize = float32(size)
			a.terminalHighlightSettings(c)
			a.terminalOutputSetting(c)
			a.terminalTelemetrySetting(c)

			ui.Text(c, a.T("Updates")).FontSize(13).Bold()
			ui.Text(c, a.T("Version %s. Installed builds verify signed updates.", a.AppVersion())).FontSize(11).TextColor(c.Theme().TextMuted)
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, a.T("Check for updates")).Clicked() {
					a.CheckForUpdates()
				}
				if a.UpdateAvailable() {
					if ui.PrimaryButton(c, a.T("Install and restart")).Clicked() {
						a.InstallUpdate()
					}
				}
			})
			if status := a.UpdateStatus(); status != "" {
				ui.Text(c, status).FontSize(11).TextColor(c.Theme().TextMuted)
			}

			if a.saveErr != nil {
				ui.Text(c, a.T(a.saveErr.Error())).TextColor(c.Theme().Danger)
			}
		})
	})
}

func (a *App) settingSwitch(c *ui.Context, label string, value *bool) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		if ui.Switch(c, value).Label(a.T(label)).Changed() {
			_ = a.persist()
		}
		ui.Text(c, a.T(label))
	})
}

func (a *App) sidebar(c *ui.Context, colors theme.Palette, inTerminal bool) {
	// In glass mode the navigation pane floats inside the canvas. The
	// outer slot keeps its old width, including in narrow and split views.
	slot := ui.Column(c).Width(sidebarWidth)
	if a.glassAppearance() {
		slot.Padding(6, 0, 10, 10)
	}
	slot.Children(func() {
		sidebar := ui.Column(c.Key("sidebar")).Fill()
		if a.glassAppearance() {
			sidebar.Radius(20).Clip()
			if !c.Preferences().HighContrast {
				sidebar.Shadow(0, 2, 10, 0, ui.RGBA(0, 0, 0, 0.10))
			}
		}
		a.navigationSurface(c, sidebar, colors.Sidebar)
		sidebar.Children(func() { a.sidebarContents(c, colors, inTerminal) })
	})
}

const sidebarLayoutDuration = 240 * time.Millisecond

func (a *App) sidebarContents(c *ui.Context, colors theme.Palette, inTerminal bool) {
	hostsOnly := inTerminal && !a.terminalFullNavigation
	ui.Row(c.Key("sidebar-brand")).Shrink(0).Padding(16, 18, 2, 16).Gap(10).AlignItems(ui.Center).
		Children(func() {
			workspaceBrandIcon(c)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, brand.Name).Bold()
				ui.Text(c, a.T("SSH workspace")).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
			})
		})

	listOnPage := a.Section == SectionServices || a.Section == SectionKnownHosts || a.Section == SectionVNC ||
		a.Section == SectionDatabase || a.Section == SectionProxmox ||
		(a.Section == SectionHosts && len(a.Sessions) == 0 && !a.hostEditor && !a.sftpOpen)
	if !listOnPage {
		ui.Row(c.Key("sidebar-search")).Padding(10, 12, 12, 12).
			Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconSearch).FontSize(15).TextColor(c.Theme().TextMuted)
			ui.TextInput(c, &a.Query).Placeholder(a.T("Search hosts")).Label(a.T("Search hosts")).Grow(1).OnChange(func() {
				a.Selected = ""
			})
			if inTerminal && !hostsOnly {
				label := a.T("Show saved hosts only")
				if ui.ButtonBase(c.Key("show-saved-hosts")).Label(label).Tooltip(label).Size(30, 30).Radius(6).
					KeepFocus().Expanded(false).Children(func() {
					ui.Icon(c, iconHosts).FontSize(15)
				}).Clicked() {
					a.terminalFullNavigation = false
					c.Invalidate()
				}
			}
		})
	}

	body := ui.Box(c.Key("sidebar-body")).Grow(1).MinHeight(0).FillWidth().Clip()
	target := float32(0)
	if hostsOnly {
		target = 1
	}
	progress := body.Animate("expand-hosts", target, sidebarLayoutDuration)
	body.Children(func() {
		// Keep navigation in place beneath the host panel so its scroll
		// position and the Hosts button's bounds survive both transitions.
		nav := ui.Column(c.Key("sidebar-navigation-slot")).Fill().MinHeight(0).
			Opacity(1 - progress).IgnoreInput(hostsOnly).AccessHidden(hostsOnly)
		var hostButton ui.Rect
		nav.Children(func() { hostButton = a.sidebarNavigation(c) })
		if !hostsOnly && progress == 0 {
			return
		}
		viewport := body.Bounds()
		anchorHeight := min(hostButton.H, viewport.H)
		anchorTop := min(max(hostButton.Y-viewport.Y, 0), viewport.H-anchorHeight)
		panel := ui.Column(c.Key("sidebar-saved-hosts")).Label(a.T("Saved hosts")).
			Absolute().Left(0).Right(0).
			Top(anchorTop * (1 - progress)).Bottom((viewport.H - anchorTop - anchorHeight) * (1 - progress)).
			Clip().IgnoreInput(!hostsOnly).AccessHidden(!hostsOnly)
		panel.Children(func() {
			hosts := a.visibleHosts(false)
			a.savedHostsHeading(c, len(hosts), hostsOnly)
			a.savedHostList(c, colors, hosts)
		})
	})
}

func (a *App) sidebarNavigation(c *ui.Context) ui.Rect {
	selected := string(a.Section)
	if a.Section == SectionHosts && len(a.Sessions) == 0 && !a.sftpOpen && !a.hostEditor {
		selected = string(SectionKnownHosts)
	}
	previous := selected
	var hostButton ui.Rect
	item := func(section Section, icon *ui.SVG, label string) ui.Element {
		return navigationSelectionMotion(c, ui.SidebarItem(c, string(section), icon, a.T(label)))
	}
	navigation := ui.Sidebar(c.Key("sidebar-navigation"), &selected, func() {
		item(SectionServices, iconPlug, "Services")
		hostButton = item(SectionKnownHosts, iconHosts, "Hosts").Label(a.T("Hosts")).Bounds()
		item(SectionVNC, iconDesktop, "VNC")
		item(SectionPersistentSSH, iconTerminal, "Persistent sessions")
		item(SectionDatabase, iconDatabase, "Databases (Beta)")
		item(SectionKeychain, iconKeychain, "Keychain")
		item(SectionSnippets, iconSnippets, "Snippets")
		item(SectionPorts, iconPorts, "Port Forwarding")
		item(SectionProxmox, iconDesktop, "Proxmox VE")
		item(SectionSettings, iconSettings, "Settings")
	}).Label(a.T("Workspace navigation")).FillWidth().Grow(1).MinHeight(0)
	if a.glassAppearance() {
		navigation.Background(ui.Transparent)
	}
	navigation.Changed()
	if selected != previous {
		if a.hostEditor && (a.Section == SectionVNC || Section(selected) == SectionVNC) {
			a.CancelHostEditor()
		}
		a.Section = Section(selected)
		_ = a.persist()
		c.Invalidate()
	}
	return hostButton
}

func (a *App) savedHostsHeading(c *ui.Context, count int, showNavigation bool) {
	ui.Row(c).Shrink(0).MinHeight(35).Padding(4, 14).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.T("Saved hosts")).Grow(1).MinWidth(0).FontSize(12).FontWeight(600).
			TextColor(c.Theme().TextMuted).SingleLine()
		if count > 0 {
			ui.Badge(c, strconv.Itoa(count))
		}
		if showNavigation {
			label := a.T("Show full navigation")
			if ui.Button(c.Key("sidebar-layout"), a.T("Navigation")).Label(label).Tooltip(label).
				Height(26).FontSize(11).Shrink(0).KeepFocus().Expanded(false).Clicked() {
				a.terminalFullNavigation = true
				c.Invalidate()
			}
		}
	})
}

func (a *App) savedHostList(c *ui.Context, colors theme.Palette, hosts []domain.Host) {
	ui.Scroll(c.Key("saved-hosts-list")).Label(a.T("Saved host list")).Grow(1).MinHeight(0).FillWidth().
		Padding(0, 12, 8, 12).Children(func() {
		ui.Column(c).FillWidth().Gap(5).Children(func() { a.savedHostRows(c, colors, hosts) })
	})
}

func (a *App) savedHostRows(c *ui.Context, colors theme.Palette, hosts []domain.Host) {
	if len(hosts) == 0 {
		a.emptySavedHosts(c)
	}
	a.groupedHostRows(c, colors, hosts)
}

func (a *App) groupedHostRows(c *ui.Context, colors theme.Palette, hosts []domain.Host) {
	drawGroupedConnections(a, c, hosts, strings.TrimSpace(a.Query) != "", func(host domain.Host) string {
		return a.connectionGroups.Name(hostConnectionRef(host), host.Group)
	}, connectionRows[domain.Host], func(c *ui.Context, host domain.Host) { a.hostRow(c, colors, host) })
}

func (a *App) emptySavedHosts(c *ui.Context) {
	title, detail := "No hosts found", "Try another name or group."
	if strings.TrimSpace(a.Query) == "" {
		title, detail = "No saved hosts", "Add or import from the Hosts page."
	}
	t := c.Theme()
	ui.Row(c).FillWidth().Padding(8).Gap(9).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, iconHosts).FontSize(18).Shrink(0).TextColor(t.TextMuted)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, a.T(title)).FontSize(13).FontWeight(600)
			ui.Text(c, a.T(detail)).FontSize(11).TextColor(t.TextMuted)
		})
	})
}

func (a *App) hostRow(c *ui.Context, colors theme.Palette, host domain.Host) {
	t := c.Theme()
	selected := a.Selected == host.ID
	address := host.Address()
	tooltip := address
	icon := savedHostIcon(host)
	if icon.path != nil {
		tooltip += "\n" + a.T(icon.label)
	}
	row := ui.ButtonBase(c.Key(host.ID)).Label(host.Label).Tooltip(tooltip).
		FillWidth().MinHeight(48).Padding(7, 8).Justify(ui.Start).Radius(9).FocusRingOffset(-2)
	surface, border := colors.PanelRaised, colors.SidebarLine
	prefs := c.Preferences()
	if prefs.HighContrast {
		border = t.Border
	} else if a.glassAppearance() && !prefs.ReduceTransparency {
		surface, border = t.Text.Alpha(0.05), t.Text.Alpha(0.10)
	}
	switch {
	case row.Pressed():
		surface = t.SurfacePressed
	case selected || row.Hovered():
		surface = t.SurfaceHover
	}
	if selected {
		border = t.Accent
	}
	row.Background(surface).Border(1, border).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(9).AlignItems(ui.Center).Children(func() {
			hostIconBadge(c, icon)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, host.Label).FontSize(13).FontWeight(600).SingleLine()
				ui.Text(c, address).FontSize(11).TextColor(t.TextMuted).SingleLine()
			})
		})
	})
	row.ContextMenu(func(m *ui.Menu) { a.hostConnectionActions(m, host) })
	if row.Clicked() {
		a.Selected = host.ID
		a.OpenHost(host)
	}
}

func (a *App) hostConnectionActions(m *ui.Menu, host domain.Host) {
	if a.mobile == nil && m.Item(a.T("Open")).Chosen() {
		a.OpenHost(host)
	}
	if host.Protocol == domain.ProtocolSSH {
		if m.Item(a.T("Open persistent SSH session")).Chosen() {
			a.Selected = host.ID
			a.openHost(host, true)
		}
		if m.Item(a.T("Run persistent task")).Chosen() {
			a.beginPersistentTask(host)
		}
		if m.Item(a.T("Find persistent sessions")).Chosen() {
			a.findRemotePersistentSSH(host)
		}
	}
	if isProxmoxHost(host) && m.Item(a.T("Open Proxmox panel")).Chosen() {
		a.openProxmoxHost(host)
	}
	if host.Protocol == domain.ProtocolSSH && m.Item(a.T("Redetect host system")).Chosen() {
		a.redetectHostOS(host)
	}
	if m.Item(a.T("Edit")).Chosen() {
		a.EditHost(host.ID)
	}
	if m.Item(a.T("Change group…")).Chosen() {
		a.openConnectionGroupDialog(savedHostSection(host), hostConnectionRef(host))
	}
	if a.mobile == nil {
		m.Separator()
		if m.Item(a.T("Delete")).Chosen() {
			a.DeleteHost(host.ID)
		}
	}
}

func (a *App) hostEditorView(c *ui.Context, colors theme.Palette) {
	editor := a.hostKey
	title := "Add host"
	if a.editingHost != "" {
		title = "Edit host"
	}
	if a.Section == SectionVNC {
		title = "Add VNC"
		if a.editingHost != "" {
			title = "Edit VNC"
		}
	}
	ui.Column(c).Fill().Background(colors.Panel).Children(func() {
		ui.Row(c).Padding(14, 18).Gap(8).Children(func() {
			ui.Text(c, a.T(title)).FontSize(20).Bold()
			ui.Spacer(c)
			if ui.Button(c, a.T("Cancel")).Clicked() {
				a.CancelHostEditor()
			}
			if (a.mobile == nil || a.hostDraft.Protocol.IsRemoteDesktop()) && ui.Button(c, a.T("Test connection")).
				Disabled(editor.importing || a.hostTesting || a.hostDraft.Hostname == "" || a.hostDraft.Protocol == domain.ProtocolLocal).Clicked() {
				a.TestHostDraft()
			}
			if ui.PrimaryButton(c, a.T("Save")).Disabled(editor.importing).Clicked() {
				if err := a.SaveHostEditor(); err != nil {
					editor.err = err
				}
			}
		})
		if !a.hostEditor {
			return
		}
		ui.Divider(c).Background(c.Theme().Border)
		if editor.err != nil {
			ui.Text(c, a.T(editor.err.Error())).Padding(6, 18).TextColor(c.Theme().Danger)
		}
		ui.Scroll(c).Grow(1).Padding(18).Children(func() {
			ui.Column(c).MaxWidth(560).Gap(12).Children(func() {
				a.field(c, "Label", &a.hostDraft.Label, "Production gateway")
				a.field(c, "Hostname", &a.hostDraft.Hostname, "server.example.net")
				if a.hostDraft.Protocol != domain.ProtocolVNC {
					placeholder := "root"
					if a.hostDraft.Protocol == domain.ProtocolRDP {
						placeholder = ""
					}
					a.field(c, "Username", &a.hostDraft.Username, placeholder)
				}
				ui.Row(c).Gap(12).Children(func() {
					portWidth := float32(150)
					if a.mobile != nil {
						portWidth = 96
					}
					ui.Column(c).Width(portWidth).Children(func() {
						ui.Text(c, a.T("Port")).FontSize(12).TextColor(c.Theme().TextMuted)
						port := fmt.Sprint(a.hostDraft.Port)
						if ui.TextInput(c, &port).Label(a.T("Port")).Changed() {
							if n, err := strconv.Atoi(strings.TrimSpace(port)); err == nil {
								a.hostDraft.Port = n
							}
						}
					})
				})
				ui.Row(c).FillWidth().AlignItems(ui.End).Gap(12).Children(func() {
					if a.Section != SectionVNC {
						a.hostProtocolSelector(c)
					}
					a.hostIconSelector(c)
				})
				if a.hostDraft.Protocol == domain.ProtocolSSH || a.hostDraft.Protocol == domain.ProtocolVNC {
					a.jumpHostSelector(c)
				}
				if a.hostDraft.Protocol == domain.ProtocolRDP {
					a.field(c, "Windows domain", &a.hostDraft.RDPDomain, "")
					a.field(c, "Server certificate SHA-256", &a.hostDraft.RDPCertificate, "")
					ui.Text(c, a.T("For a self-signed RDP certificate, enter the fingerprint obtained from the server administrator.")).
						FontSize(11).TextColor(c.Theme().TextMuted)
				}
				if a.hostDraft.Protocol == domain.ProtocolVNC && a.hostDraft.JumpHostID == "" {
					ui.Text(c, a.T("Direct VNC is unencrypted. Choose an SSH jump host for an encrypted route.")).
						FontSize(11).TextColor(c.Theme().TextMuted)
				}
				if a.hostDraft.Protocol == domain.ProtocolET {
					ui.Column(c).Width(150).Children(func() {
						ui.Text(c, a.T("ET port")).FontSize(12).TextColor(c.Theme().TextMuted)
						etPort := fmt.Sprint(a.hostDraft.ETPort)
						if ui.TextInput(c, &etPort).Label(a.T("ET port")).Changed() {
							if n, err := strconv.Atoi(strings.TrimSpace(etPort)); err == nil {
								a.hostDraft.ETPort = n
							}
						}
					})
				}
				if a.hostDraft.Protocol == domain.ProtocolMosh || a.hostDraft.Protocol == domain.ProtocolET {
					ui.Text(c, a.T("Uses the installed system client and its authentication settings. Test connection checks client availability.")).FontSize(11).TextColor(c.Theme().TextMuted)
				}
				if a.hostDraft.Protocol == domain.ProtocolSerial {
					ui.Row(c).Gap(12).Children(func() {
						ui.Column(c).Grow(1).Children(func() {
							ui.Text(c, a.T("Baud rate")).FontSize(12).TextColor(c.Theme().TextMuted)
							baud := fmt.Sprint(a.hostDraft.BaudRate)
							if ui.TextInput(c, &baud).Label(a.T("Baud rate")).Changed() {
								if n, err := strconv.Atoi(strings.TrimSpace(baud)); err == nil {
									a.hostDraft.BaudRate = n
								}
							}
						})
						ui.Column(c).Width(110).Children(func() {
							ui.Text(c, a.T("Data bits")).FontSize(12).TextColor(c.Theme().TextMuted)
							bits := fmt.Sprint(a.hostDraft.DataBits)
							ui.Select(c, &bits, []string{"5", "6", "7", "8"})
							a.hostDraft.DataBits, _ = strconv.Atoi(bits)
						})
						ui.Column(c).Width(110).Children(func() {
							ui.Text(c, a.T("Stop bits")).FontSize(12).TextColor(c.Theme().TextMuted)
							stop := fmt.Sprint(a.hostDraft.StopBits)
							ui.Select(c, &stop, []string{"1", "2"})
							a.hostDraft.StopBits, _ = strconv.Atoi(stop)
						})
						ui.Column(c).Width(120).Children(func() {
							ui.Text(c, a.T("Parity")).FontSize(12).TextColor(c.Theme().TextMuted)
							a.selectValue(c, &a.hostDraft.Parity, []string{"none", "odd", "even", "mark", "space"}, []string{"None", "Odd", "Even", "Mark", "Space"}, "Parity")
						})
					})
				}
				if !a.hostDraft.Protocol.IsRemoteDesktop() {
					a.hostIdentitySelector(c)
				}
				ui.Column(c).Children(func() {
					passwordLabel := "Password"
					if a.hostDraft.Protocol == domain.ProtocolVNC {
						passwordLabel = "VNC password"
					}
					ui.Text(c, a.T(passwordLabel)).FontSize(12).TextColor(c.Theme().TextMuted)
					ui.TextInput(c, &a.hostDraft.Password).Label(a.T(passwordLabel)).Password()
				})
				if !a.hostDraft.Protocol.IsRemoteDesktop() {
					a.hostPrivateKeyFields(c)
				}
				if a.hostDraft.Protocol == domain.ProtocolSSH || a.hostDraft.Protocol == domain.ProtocolLocal {
					a.terminalHostLogSettings(c)
				}
				if a.mobile != nil && a.editingHost != "" && ui.Button(c, a.T("Delete host")).Clicked() {
					a.mobile.deleteHost = a.editingHost
				}
				if !a.hostTestStatus.Empty() {
					color := c.Theme().TextMuted
					if !a.hostTesting && !a.hostTestFailed {
						color = c.Theme().Success
					} else if !a.hostTesting {
						color = c.Theme().Danger
					}
					ui.Text(c, a.hostTestStatus.Text(a.Locale())).FontSize(12).TextColor(color).Selectable()
				}
			})
		})
	})
}

func (a *App) hostProtocolSelector(c *ui.Context) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
		ui.Text(c, a.T("Protocol")).FontSize(12).TextColor(c.Theme().TextMuted)
		values := []string{"ssh", "vnc", "rdp"}
		labels := []string{"SSH", "VNC", "RDP"}
		if a.mobile == nil {
			values = append(values, "local", "telnet", "serial", "mosh", "et")
			labels = append(labels, "Local terminal", "Telnet", "Serial", "Mosh", "ET")
		}
		previous := a.hostDraft.Protocol
		value := string(previous)
		if !a.selectValue(c, &value, values, labels, "Protocol").FillWidth().MinWidth(0).Changed() {
			return
		}
		next := domain.Protocol(value)
		a.hostDraft.Protocol = next
		a.hostTestStatus = i18n.Message{}
		if next != domain.ProtocolSSH && next != domain.ProtocolVNC {
			a.hostDraft.JumpHostID = ""
		}
		// Carry the default across protocols without overriding a custom port.
		defaultPort := func(protocol domain.Protocol) int {
			switch protocol {
			case domain.ProtocolSSH:
				return 22
			case domain.ProtocolTelnet:
				return 23
			default:
				return protocol.DesktopPort()
			}
		}
		if a.hostDraft.Port == 0 || a.hostDraft.Port == defaultPort(previous) {
			a.hostDraft.Port = defaultPort(next)
		}
	})
}

func (a *App) field(c *ui.Context, label string, value *string, placeholder string) {
	ui.Column(c).Children(func() {
		ui.Text(c, a.T(label)).FontSize(12).TextColor(c.Theme().TextMuted)
		ui.TextInput(c, value).Label(a.T(label)).Placeholder(a.T(placeholder))
	})
}

func (a *App) sessionTabs(c *ui.Context) {
	tabs := ui.ScrollHorizontal(c.Key("session-tabs")).Label(a.T("Session tabs")).Grow(1).
		TrackScroll(&a.sessionTabScroll).HandleInput(a.scrollSessionTabs)
	if a.glassAppearance() {
		tabs.Height(32).Radius(16)
		a.navigationSurface(c, tabs, c.Theme().Surface)
	} else {
		tabs.FillHeight()
	}
	tabs.Children(func() {
		row := ui.Row(c).Gap(2).Padding(6).AlignItems(ui.Center)
		if a.glassAppearance() {
			row.Padding(3)
		}
		row.Children(func() {
			activeRoot := a.Active
			if active, ok := a.session(activeRoot); ok && active.RootID != "" {
				activeRoot = active.RootID
			}
			for _, session := range a.Sessions {
				if session.RootID != "" {
					continue
				}
				title := session.TabTitle()
				selected := activeRoot == session.ID && a.Section == SectionHosts
				status := a.sessionStatusLabel(session)
				if a.isPersistentSSHSession(session.ID) {
					status += " · " + a.T("Persistent")
				}
				tab := ui.ButtonBase(c.Key("tab-"+session.ID)).Label(title).Description(status).
					Tooltip(title+"\n"+status).
					Shrink(0).Padding(6, 9).Radius(6).FocusRingOffset(-2)
				if a.glassAppearance() {
					tab.Padding(3, 8).Radius(13)
				}
				if activeRoot == session.ID && a.revealedTab != activeRoot {
					tab.ScrollIntoView()
				}
				if selected {
					a.selectedSessionTab(c, tab)
				} else if a.glassAppearance() {
					a.navigationFeedback(c, tab, false)
				} else if tab.Hovered() {
					tab.Background(c.Theme().SurfaceHover)
				}
				tab.Children(func() {
					ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(18, 18).Shrink(0).Radius(4).Center().
							Background(c.Theme().Selection).Children(func() {
							ui.Icon(c, a.sessionTabIcon(session)).FontSize(14).TextColor(c.Theme().Text)
						})
						ui.Text(c, title).SingleLine().MaxWidth(180)
						ui.Box(c).Size(8, 8).Shrink(0).Radius(4).Background(sessionTabStatusColor(c.Theme(), session))
						if ui.ButtonBase(c).Label(a.T("Close %s", title)).Tooltip(a.T("Close")).Disabled(!a.canCloseSession(session.ID)).
							Size(20, 20).Radius(4).FocusRingOffset(-1).Children(func() {
							ui.Icon(c, iconClose).FontSize(11)
						}).Clicked() {
							a.CloseSession(session.ID)
						}
					})
				})
				tab.ContextMenu(func(m *ui.Menu) {
					target := a.tabPaneTarget(session.ID)
					owner := a.paneOwner(target)
					if session.IsTerminal() {
						a.monitorMenu(m, owner)
						a.fileManagerMenu(m, owner)
						m.Separator()
						a.splitMenu(m, target)
						a.terminalHighlightMenu(m, owner)
						a.terminalOutputMenu(m, owner)
						m.Separator()
					}
					if m.Item(a.T("Rename tab…")).ID("rename-tab").Chosen() {
						a.tabRename = &tabRenameDialog{id: session.ID, name: title}
					}
					disabled := !a.canCloseSession(session.ID)
					if session.IsTerminal() {
						closePane := m.Item(a.T(shortcutLabel(domain.ShortcutClosePane))).ID(string(domain.ShortcutClosePane))
						if mods, key := shortcutKey(a.shortcuts()[domain.ShortcutClosePane]); key != ui.KeyUnknown {
							closePane.Shortcut(mods, key)
						}
						if closePane.Chosen() {
							a.closePane(target)
						}
					}
					closeTab := m.Item(a.T("Close tab")).ID("close-tab").Disabled(disabled)
					if !session.IsTerminal() {
						if mods, key := shortcutKey(a.shortcuts()[domain.ShortcutClosePane]); key != ui.KeyUnknown {
							closeTab.Shortcut(mods, key)
						}
					}
					if closeTab.Chosen() {
						a.CloseSession(session.ID)
					}
				})
				if tab.Clicked() {
					a.SelectSession(session.ID)
				}
			}
			a.revealedTab = activeRoot
		})
	})
}

func (a *App) sessionTabIcon(session domain.Session) *ui.SVG {
	switch {
	case session.Kind == domain.SessionDatabase:
		if db := a.database.sessions[session.ID]; db != nil {
			icon, _ := databaseBrandIcon(db.config.Engine)
			return icon
		}
		return iconDatabase
	case session.Desktop != "":
		return iconDesktop
	case session.Local || session.Kind == domain.SessionProxmoxConsole:
		return iconTerminal
	default:
		return iconHosts
	}
}

func sessionTabStatusColor(t *ui.Theme, session domain.Session) ui.Color {
	switch session.Status {
	case domain.SessionConnected:
		return t.Success
	case domain.SessionClosed:
		if session.Error != "" || (session.ExitCode != nil && *session.ExitCode != 0) {
			return t.Danger
		}
	}
	return t.TextMuted
}

func (a *App) scrollSessionTabs(ev ui.InputEvent) bool {
	// ScrollHorizontal already handles horizontal touchpads and Shift+wheel.
	// Route an ordinary vertical wheel to this strip's horizontal offset too.
	if ev.Kind != ui.InputScroll || ev.DX != 0 || ev.DY == 0 ||
		ev.Mods&(ui.Shift|ui.Ctrl|ui.Alt|ui.Super) != 0 || a.sessionTabScroll.MaxX <= 0 {
		return false
	}
	a.sessionTabScroll.X = max(0, min(a.sessionTabScroll.X+ev.DY, a.sessionTabScroll.MaxX))
	return true
}

func (a *App) newTerminalButton(c *ui.Context) {
	button := ui.ButtonBase(c).Label(a.T("New local terminal")).Tooltip(a.T("New local terminal")).Size(28, 28).Shrink(0).Radius(6).FocusRingOffset(-2)
	if a.glassAppearance() {
		button.Size(32, 32)
	}
	if a.toolbarButton(c, button).Children(func() {
		icon := ui.Icon(c, iconPlus).FontSize(14)
		a.pressIconFeedback(c, button, icon)
	}).Clicked() {
		a.OpenLocalTerminal()
	}
}

func (a *App) emptyWorkSurface(c *ui.Context, colors theme.Palette) {
	ui.Column(c).Fill().Background(colors.Panel).Center().Padding(48).Children(func() {
		ui.Box(c).Size(64, 64).Radius(18).Background(c.Theme().Surface).Children(func() {
			ui.Icon(c, iconTerminal).FontSize(28).TextColor(c.Theme().Accent)
		})
		ui.Text(c, a.T("Open a host to begin")).FontSize(22).Bold()
		ui.Text(c, a.T("Native sessions and SFTP will appear here.")).TextColor(c.Theme().TextMuted).TextAlign(ui.Center)
		if ui.PrimaryButton(c, a.T("New Local Terminal")).Clicked() {
			a.OpenLocalTerminal()
		}
	})
}

func (a *App) activeTerminal(c *ui.Context, colors theme.Palette) {
	a.workspacePane(c, a.Active, colors, false)
}

func (a *App) sessionPane(c *ui.Context, colors theme.Palette, id string, autoFocus, compact bool) {
	session, ok := a.session(id)
	if !ok {
		a.emptyWorkSurface(c, colors)
		return
	}
	if a.connectionSessionView(c, session, a.paneViewport.size.width) {
		return
	}
	if a.sshConnectionView(c, session, colors, autoFocus) {
		return
	}
	surface := ui.Column(c).Fill().Background(colors.Panel)
	surface.Children(func() {
		a.sshReconnectStatus(c, session)
		a.terminalMarkdownPanel(c, id, compact)
		term := a.terminals[id]
		if term == nil {
			ui.Column(c).Fill().Center().Children(func() {
				ui.Icon(c, iconTerminal).FontSize(24).TextColor(c.Theme().TextMuted)
				if session.Error != "" && a.sshSessions[id] == nil {
					ui.Text(c, a.T("Connection failed")).Bold()
					ui.Text(c, a.T(session.Error)).TextColor(c.Theme().Danger).TextAlign(ui.Center).MaxWidth(560)
				} else if session.Status == domain.SessionClosed {
					ui.Text(c, a.sessionStatusLabel(session)).TextColor(c.Theme().TextMuted)
				} else {
					ui.Text(c, a.T("Connecting...")).TextColor(c.Theme().TextMuted)
				}
			})
			// Pending connections participate in pane navigation before the PTY exists.
			a.terminalFocus(surface.Focusable().FocusRing(false), id, autoFocus)
			return
		}
		a.terminalViewport(c, id, func() {
			view := a.desktopCommandTerminal(c.Key("command-terminal"), id, term).Fill()
			a.terminalFocus(view, id, autoFocus)
		})
		a.terminalHighlightView(c, id, session.Status == domain.SessionConnected, false, func(command string) {
			term.Send([]byte(command + "\r"))
		})
	})
}

// connectionSessionView renders the connection types shared by the desktop and mobile shells.
func (a *App) connectionSessionView(c *ui.Context, tab domain.Session, width float32) bool {
	switch {
	case tab.Kind == domain.SessionDatabase:
		if session := a.database.sessions[tab.ID]; session != nil {
			a.databaseTab(c.Key(tab.ID), session, width >= 760)
		}
	case tab.Kind == domain.SessionProxmox:
		if session := a.proxmox.sessions[tab.ID]; session != nil {
			a.proxmoxTab(c.Key(tab.ID), session)
		}
	case tab.Kind == domain.SessionProxmoxConsole:
		if console := a.proxmox.consoles[tab.ID]; console != nil {
			a.proxmoxConsoleView(c.Key(tab.ID), tab, console)
		}
	case tab.Desktop != "":
		a.remoteDesktopView(c.Key(tab.ID), tab)
	default:
		return false
	}
	return true
}

func (a *App) sftpView(c *ui.Context, colors theme.Palette) {
	ui.Column(c).Fill().Background(colors.Panel).Children(func() {
		ui.Row(c).Padding(10, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "SFTP").Bold()
			parts := []string{"/"}
			for _, part := range strings.Split(strings.TrimPrefix(a.sftpPath, "/"), "/") {
				if part != "" {
					parts = append(parts, part)
				}
			}
			chosen := len(parts) - 1
			crumb := ui.Breadcrumbs(c, parts, &chosen).Label(a.T("Remote path")).Grow(1)
			if crumb.Changed() {
				a.loadSFTP(breadcrumbPath(parts, chosen))
			}
			if ui.Button(c, a.T("Refresh")).Clicked() {
				a.SFTPRefresh()
			}
			if ui.Button(c, a.T("Upload")).Clicked() {
				a.SFTPUpload()
			}
			if ui.Button(c, a.T("Folder")).Clicked() {
				a.SFTPUploadFolder()
			}
			if ui.Button(c, a.T("Up")).Clicked() {
				a.SFTPUp()
			}
			if ui.Button(c, a.T("Close")).Clicked() {
				a.CloseSFTP()
			}
		})
		ui.Divider(c).Background(c.Theme().Border)
		ui.Row(c).Padding(4, 14).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T("%d entries", len(a.sftpEntries))).FontSize(11).TextColor(c.Theme().TextMuted)
			if a.sftpNotice != "" {
				ui.Text(c, a.sftpNotice).FontSize(11).TextColor(c.Theme().Success)
			}
			if a.sftpError != "" {
				ui.Text(c, a.T(a.sftpError)).FontSize(11).TextColor(c.Theme().Danger).SingleLine()
			}
			ui.Spacer(c)
			if a.sftpSelected != "" {
				ui.Text(c, path.Base(a.sftpSelected)).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
			}
		})
		ui.Divider(c).Background(c.Theme().Border)
		if a.sftpLoading {
			ui.Column(c).Fill().Center().Children(func() {
				ui.Text(c, a.T("Loading directory...")).TextColor(c.Theme().TextMuted)
			})
			return
		}
		if a.sftpError != "" && len(a.sftpEntries) == 0 {
			ui.Column(c).Fill().Center().Padding(24).Children(func() {
				ui.Text(c, a.T("SFTP failed")).Bold()
				ui.Text(c, a.T(a.sftpError)).TextColor(c.Theme().Danger).TextAlign(ui.Center)
			})
			return
		}
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			ui.Scroll(c).Width(420).MaxWidthPercent(50).MinHeight(0).Padding(10).Children(func() {
				ui.Column(c).WidthPercent(100).AlignItems(ui.Start).Justify(ui.Start).Gap(1).Children(func() {
					if len(a.sftpEntries) == 0 {
						ui.Column(c).FillWidth().Padding(32).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, a.T("This directory is empty")).Bold()
							ui.Text(c, a.T("Upload a file to get started.")).FontSize(12).TextColor(c.Theme().TextMuted)
						})
						return
					}
					for _, entry := range a.sftpEntries {
						entry := entry
						label := entry.Name
						if entry.Dir {
							label += "/"
						}
						row := ui.ButtonBase(c.Key(entry.Path)).Label(label).Justify(ui.Start).AlignSelf(ui.Stretch).WidthPercent(100).Padding(7, 9).Radius(5)
						if a.sftpSelected == entry.Path || row.Hovered() {
							row.Background(c.Theme().SurfaceHover)
						}
						row.Children(func() {
							ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Icon(c, iconFolder(entry.Dir)).FontSize(13).TextColor(c.Theme().TextMuted)
								ui.Text(c, label).SingleLine().Grow(1)
								if !entry.Dir {
									ui.Text(c, formatBytes(entry.Size)).FontSize(11).TextColor(c.Theme().TextMuted)
								}
							})
						})
						row.ContextMenu(func(m *ui.Menu) {
							if entry.Dir {
								if m.Item(a.T("Download folder")).Chosen() {
									a.downloadSFTP(entry.Path, true)
								}
							} else if m.Item(a.T("Download")).Chosen() {
								a.downloadSFTP(entry.Path, false)
							}
						})
						if row.Clicked() {
							a.SFTPOpen(entry)
						}
					}
				})
			})
			ui.Divider(c).Background(c.Theme().Border)
			a.sftpPreviewView(c)
		})
		if len(a.Transfers()) > 0 || a.transferSaveError() != "" {
			ui.Divider(c).Background(c.Theme().Border)
			a.transferList(c, a.sftpTransferRoute.identity, 160, "")
		}
	})
}

func transferColor(c *ui.Context, status domain.TransferStatus) ui.Color {
	switch status {
	case domain.TransferDone, domain.TransferSkipped:
		return c.Theme().Success
	case domain.TransferFailed:
		return c.Theme().Danger
	default:
		return c.Theme().TextMuted
	}
}

func breadcrumbPath(parts []string, chosen int) string {
	if chosen <= 0 {
		return "/"
	}
	if chosen >= len(parts) {
		chosen = len(parts) - 1
	}
	return "/" + strings.Join(parts[1:chosen+1], "/")
}

func iconFolder(dir bool) *ui.SVG {
	if dir {
		return iconFolderClosed
	}
	return iconFile
}

func formatBytes(size int64) string {
	if size < 1024 {
		return fmt.Sprintf("%d B", size)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	value := float64(size)
	for _, unit := range units {
		value /= 1024
		if value < 1024 {
			return fmt.Sprintf("%.1f %s", value, unit)
		}
	}
	return fmt.Sprintf("%.1f PB", value/1024)
}

func sectionTitle(section Section) string {
	switch section {
	case SectionServices:
		return "Services"
	case SectionKeychain:
		return "Keychain"
	case SectionSnippets:
		return "Snippets"
	case SectionPorts:
		return "Port Forwarding"
	case SectionKnownHosts:
		return "Known Hosts"
	case SectionVNC:
		return "VNC"
	case SectionDatabase:
		return "Databases (Beta)"
	case SectionProxmox:
		return "Proxmox VE"
	case SectionPersistentSSH:
		return "Persistent sessions"
	case SectionSettings:
		return "Settings"
	default:
		return "Hosts"
	}
}
