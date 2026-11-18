package app

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"netcatty/internal/domain"
	"netcatty/internal/plugins/builtin"
	"netcatty/internal/theme"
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
	// Always paint a complete backing, including around floating navigation.
	// Per-region native glass alone can expose the system's material.
	c.Root().Background(appTheme.Background)
	a.syncWindowButtonsTheme(dark)

	ui.Column(c).Fill().Children(func() {
		a.integratedHeader(c, colors)
		a.workspace(c, colors)
	})
}

func (a *App) workspace(c *ui.Context, colors theme.Palette) {
	ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
		if !a.Settings.SidebarHidden {
			a.sidebar(c, colors)
			if !a.glassAppearance() {
				ui.Divider(c).Background(colors.SidebarLine)
			}
		}
		// Keep the content identity and keyboard focus when navigation is
		// removed or restored before it in the layout.
		content := ui.Column(c.Key("workspace-content")).Grow(1).Background(colors.Panel)
		if a.glassAppearance() {
			content.Margin(6, 10, 10, 10).Radius(18).Clip()
			if c.Preferences().HighContrast {
				content.Border(1, c.Theme().Border)
			}
		}
		content.Children(func() {
			ui.Box(c).Grow(1).Children(func() {
				ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
					ui.Box(c).Grow(1).Children(func() {
						if a.Section != SectionHosts {
							a.sectionPage(c, colors)
						} else if a.sftpOpen {
							a.sftpView(c, colors)
						} else if a.hostEditor {
							a.hostEditorView(c, colors)
						} else if len(a.Sessions) == 0 {
							a.emptyWorkSurface(c, colors)
						} else {
							surface := ui.Column(c.Key("terminal-surface")).Fill()
							a.terminalShortcuts(c, surface)
							surface.Children(func() {
								if a.monitorVisible() {
									ui.SplitPercent(c.Key("system-monitor-split"), &a.monitorPercent,
										func() { a.monitorPanel(c, colors) },
										func() { a.terminalWorkspace(c, colors) },
									).Fill().SplitReset(50)
								} else {
									a.terminalWorkspace(c, colors)
								}
							})
						}
					})
					if a.AIOpen() {
						ui.Divider(c).Background(c.Theme().Border)
						a.aiPanel(c, colors)
					} else {
						ui.Box(c)
					}
				})
			})
			a.statusBar(c, colors)
		})
	})
}

func (a *App) terminalWorkspace(c *ui.Context, colors theme.Palette) {
	rootID := a.Active
	if active, ok := a.session(rootID); ok && active.RootID != "" {
		rootID = active.RootID
	}
	ui.Box(c.Key("terminal-workspace")).Fill().Clip().Children(func() {
		if root := a.splitTrees[rootID]; root != nil {
			a.paneView(c, root, colors)
		} else {
			a.activeTerminal(c, colors)
		}
	})
}

func (a *App) sectionPage(c *ui.Context, colors theme.Palette) {
	switch a.Section {
	case SectionStorage:
		a.storageView(c, false)
	case SectionSettings:
		a.settingsPage(c, colors)
	case SectionKeychain:
		a.keychainPage(c, colors)
	case SectionSnippets:
		a.snippetsPage(c, colors)
	case SectionKnownHosts:
		a.knownHostsPage(c, colors)
	case SectionPlugins:
		a.pluginsPage(c, colors)
	case SectionPorts:
		a.portForwardsPage(c, colors)
	default:
		ui.Column(c).Fill().Background(colors.Panel).Center().Padding(48).Children(func() {
			ui.Text(c, a.T(sectionTitle(a.Section))).FontSize(22).Bold()
			ui.Text(c, a.T("Native management for this section is landing next.")).TextColor(c.Theme().TextMuted)
		})
	}
}

func (a *App) pageHeader(c *ui.Context, title, subtitle, addLabel string, add func()) {
	ui.Row(c).Padding(14, 18).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Children(func() {
			ui.Text(c, a.T(title)).FontSize(22).Bold()
			ui.Text(c, a.T(subtitle)).FontSize(12).TextColor(c.Theme().TextMuted)
		})
		if ui.PrimaryButton(c, a.T(addLabel)).Clicked() {
			add()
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
						row := ui.ButtonBase(c.Key("key-" + key.ID)).Label(key.DisplayName()).FillWidth().Justify(ui.Start).Padding(12).Radius(6)
						if row.Hovered() {
							row.Background(c.Theme().SurfaceHover)
						}
						row.Children(func() {
							ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
								ui.Column(c).Grow(1).Children(func() {
									ui.Text(c, key.DisplayName()).Bold().SingleLine()
									ui.Text(c, key.PublicKey).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
								})
								ui.Text(c, a.T("Edit")).FontSize(11).TextColor(c.Theme().TextMuted)
								if ui.ButtonBase(c).Label(a.T("Delete %s", key.DisplayName())).Tooltip(a.T("Delete")).Size(26, 26).Radius(6).Children(func() {
									ui.Icon(c, iconClose).FontSize(11)
								}).Clicked() {
									a.DeleteKey(key.ID)
								}
							})
						})
						if row.Clicked() {
							a.EditKey(key.ID)
						}
					}
				}
			})
		})
	})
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
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					if ui.Button(c, a.T("Import key file")).Disabled(a.keyImporting).Clicked() {
						a.chooseKeyFile()
					}
					if a.keyFileName != "" {
						ui.Text(c, a.keyFileName).FontSize(12).TextColor(c.Theme().TextMuted).SingleLine().Shrink(1)
					}
				})
				if a.keyEncrypted {
					ui.Text(c, a.T("This private key is encrypted. Enter its passphrase before saving.")).FontSize(12).TextColor(c.Theme().Accent)
				}
				a.field(c, "Label", &a.keyDraft.Label, "Deploy key")
				ui.Column(c).Children(func() {
					ui.Text(c, a.T("Public key")).FontSize(12).TextColor(c.Theme().TextMuted)
					ui.TextArea(c, &a.keyDraft.PublicKey).Label(a.T("Public key")).Lines(3, 8).Font("monospace")
				})
				ui.Column(c).Children(func() {
					ui.Text(c, a.T("Private key")).FontSize(12).TextColor(c.Theme().TextMuted)
					if ui.TextArea(c, &a.keyDraft.PrivateKey).Label(a.T("Private key")).Lines(5, 12).Font("monospace").Changed() {
						a.keyEncrypted, a.keyFileName = false, ""
					}
				})
				ui.Column(c).Children(func() {
					ui.Text(c, a.T("Key passphrase")).FontSize(12).TextColor(c.Theme().TextMuted)
					ui.TextInput(c, &a.keyDraft.Passphrase).Label(a.T("Key passphrase")).Password()
					ui.Text(c, a.T("For encrypted private keys, enter the file's passphrase.")).FontSize(12).TextColor(c.Theme().TextMuted)
				})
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
	ui.Column(c).Fill().Background(colors.Panel).Children(func() {
		a.pageHeader(c, "Known Hosts", "Trusted host key fingerprints.", "Add host key", a.AddKnownHost)
		ui.Scroll(c).Grow(1).Padding(16).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				for _, known := range a.Known {
					known := known
					if known.Matches(a.Query) {
						a.vaultRow(c, known.Address(), known.KeyType, a.T("Delete %s", known.Address()), func() { a.DeleteKnownHost(known.ID) })
					}
				}
			})
		})
	})
}

func (a *App) pluginViewNode(c *ui.Context, pluginID string, node *pluginNode, depth int) {
	if node == nil || depth > maxPluginViewDepth {
		return
	}
	switch node.Type {
	case "column", "row":
		container := ui.Column(c)
		if node.Type == "row" {
			container = ui.Row(c)
		}
		container.FillWidth().Gap(6).Children(func() {
			for _, child := range node.Children {
				a.pluginViewNode(c, pluginID, child, depth+1)
			}
		})
	case "text":
		ui.Text(c, node.Text).FontSize(12).Selectable()
	case "button":
		if ui.Button(c, node.Text).Clicked() {
			a.TriggerPluginViewEvent(pluginID, node.Event)
		}
	case "progress":
		if node.Indeterminate {
			ui.Spinner(c).Label(a.T("Waiting for duration"))
		} else {
			ui.Progress(c, node.Value).FillWidth()
		}
	case "markdown":
		markdown.View(c, node.Text, &a.pluginMarkdownOptions).FillWidth()
	}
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
						ui.Row(c).FillWidth().Padding(12).Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Grow(1).Children(func() {
								ui.Text(c, port.Label).Bold().SingleLine()
								ui.Text(c, port.Address()).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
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
	if a.settingsShortcuts {
		a.shortcutsPage(c, colors)
		return
	}
	ui.Scroll(c.Key("settings-scroll")).Fill().Background(colors.Panel).Children(func() {
		ui.Column(c).MaxWidth(680).FillWidth().Padding(28).Gap(18).Children(func() {
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.T("Settings")).FontSize(24).Bold().Grow(1)
				if ui.Button(c, a.T("Keyboard shortcuts")).Clicked() {
					a.settingsShortcuts = true
				}
			})
			ui.Text(c, a.T("Application behavior is stored in the native vault file.")).TextColor(c.Theme().TextMuted)
			ui.Divider(c).Background(c.Theme().Border)

			ui.Text(c, a.T("Language")).FontSize(13).Bold()
			language := domain.NormalizeLanguage(a.Settings.Language)
			if a.selectValue(c.Key("language-select"), &language,
				[]string{domain.LanguageSystem, domain.LanguageEnglish, domain.LanguageChinese},
				[]string{"Follow system", "English", "简体中文"}, "Interface language").Changed() {
				_ = a.SetLanguage(language)
			}
			ui.Text(c, a.T("Language changes take effect immediately.")).FontSize(11).TextColor(c.Theme().TextMuted)

			ui.Text(c, a.T("Appearance")).FontSize(13).Bold()
			themeMode := string(a.Settings.ThemeMode)
			themeSelect := a.selectValue(c, &themeMode, []string{"system", "light", "dark"}, []string{"System", "Light", "Dark"}, "Theme")
			a.Settings.ThemeMode = domain.ThemeMode(themeMode)
			if themeSelect.Changed() {
				a.ApplyAppearance()
				_ = a.persist()
			}
			ui.Text(c, a.T("Interface style")).FontSize(13).Bold()
			style := string(domain.NormalizeUIStyle(a.Settings.UIStyle))
			if a.selectValue(c.Key("ui-style"), &style,
				[]string{"auto", "classic", "glass"},
				[]string{"Automatic", "Classic", "Liquid Glass"}, "UI style").Changed() {
				_ = a.SetUIStyle(domain.UIStyle(style))
			}
			ui.Text(c, a.T("Automatic uses Liquid Glass on supported macOS versions and Classic elsewhere.")).
				FontSize(11).TextColor(c.Theme().TextMuted)

			ui.Text(c, a.T("Connection")).FontSize(13).Bold()
			a.settingSwitch(c, "Verify SSH host keys", &a.Settings.VerifyHostKeys)
			a.settingSwitch(c, "Reconnect SSH after network drops", &a.Settings.SSHAutoReconnect)
			a.settingSwitch(c, "Confirm multi-line paste", &a.Settings.ConfirmMultiline)
			a.settingSwitch(c, "Restore sessions on launch", &a.Settings.RestoreSessions)

			ui.Text(c, a.T("File manager")).FontSize(13).Bold()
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

			ui.Text(c, a.T("AI Agent")).FontSize(13).Bold()
			ui.Text(c, a.T("Any OpenAI-compatible chat completions endpoint works.")).FontSize(11).TextColor(c.Theme().TextMuted)
			ui.Column(c).Children(func() {
				ui.Text(c, a.T("API base URL")).FontSize(12).TextColor(c.Theme().TextMuted)
				if ui.TextInput(c, &a.Settings.AIBaseURL).Label(a.T("API base URL")).Placeholder("https://api.openai.com/v1").Changed() {
					_ = a.persist()
				}
			})
			ui.Column(c).Children(func() {
				ui.Text(c, a.T("Model")).FontSize(12).TextColor(c.Theme().TextMuted)
				if ui.TextInput(c, &a.Settings.AIModel).Label(a.T("AI model")).Placeholder("gpt-4.1-mini").Changed() {
					_ = a.persist()
				}
			})
			ui.Column(c).Children(func() {
				ui.Text(c, a.T("API key")).FontSize(12).TextColor(c.Theme().TextMuted)
				if ui.TextInput(c, &a.Settings.AIAPIKey).Label(a.T("AI API key")).Password().Changed() {
					_ = a.persist()
				}
			})
			a.settingSwitch(c, "Ask before AI sends terminal input", &a.Settings.AIWriteApproval)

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

func (a *App) sidebar(c *ui.Context, colors theme.Palette) {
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
		sidebar.Children(func() { a.sidebarContents(c, colors) })
	})
}

func (a *App) sidebarContents(c *ui.Context, colors theme.Palette) {
	ui.Row(c).Padding(16, 18, 12, 16).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(28, 28).Radius(8).Background(c.Theme().Accent).Children(func() {
			ui.Text(c, "N").Bold().TextColor(c.Theme().AccentText).TextAlign(ui.Center)
		})
		ui.Column(c).Children(func() {
			ui.Text(c, "Netcatty").Bold()
			ui.Text(c, a.T("SSH workspace")).FontSize(11).TextColor(c.Theme().TextMuted)
		})
	})

	ui.Row(c).Padding(0, 12, 12, 12).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, iconSearch).FontSize(15).TextColor(c.Theme().TextMuted)
		ui.TextInput(c, &a.Query).Placeholder(a.T("Search hosts")).Label(a.T("Search hosts")).OnChange(func() {
			a.Selected = ""
		})
		add := ui.ButtonBase(c).Label(a.T("Add host")).Tooltip(a.T("Add host")).Size(28, 28).Radius(6)
		if a.glassAppearance() {
			add.Radius(14)
			a.navigationFeedback(c, add, false)
		}
		if add.Children(func() {
			icon := ui.Icon(c, iconPlus).FontSize(13)
			a.pressIconFeedback(c, add, icon)
		}).Clicked() {
			a.BeginNewHost()
		}
	})

	if a.glassAppearance() {
		// A floating pane clips at its rounded edge. Scroll navigation and
		// hosts together so neither becomes unreachable in short windows
		// or locales whose rows need more height.
		ui.Scroll(c.Key("sidebar-navigation")).Label(a.T("Workspace navigation")).
			Grow(1).FillWidth().Children(func() { a.sidebarNavigation(c, colors) })
	} else {
		a.sidebarNavigation(c, colors)
	}
}

func (a *App) sidebarNavigation(c *ui.Context, colors theme.Palette) {
	selected := string(a.Section)
	navigation := ui.Sidebar(c, &selected, func() {
		ui.SidebarSection(c, a.T("Vault"), nil, func() {
			ui.SidebarItem(c, string(SectionHosts), iconHosts, a.T("Hosts")).Children(func() {
				ui.Badge(c, fmt.Sprint(len(a.Hosts)))
			})
			ui.SidebarItem(c, string(SectionStorage), iconFolderClosed, a.T("Storage"))
			ui.SidebarItem(c, string(SectionKeychain), iconKeychain, a.T("Keychain"))
			ui.SidebarItem(c, string(SectionSnippets), iconSnippets, a.T("Snippets"))
			ui.SidebarItem(c, string(SectionPorts), iconPorts, a.T("Port Forwarding"))
			ui.SidebarItem(c, string(SectionKnownHosts), iconKnownHosts, a.T("Known Hosts"))
		})
		ui.SidebarSection(c, a.T("Application"), nil, func() {
			ui.SidebarItem(c, string(SectionPlugins), iconPlug, a.T("Plugins"))
			ui.SidebarItem(c, string(SectionSettings), iconSettings, a.T("Settings"))
		})
	})
	if a.glassAppearance() {
		navigation.Background(ui.Transparent)
	}
	navigation.Changed()
	if selected != string(a.Section) {
		a.Section = Section(selected)
		_ = a.persist()
	}

	if a.glassAppearance() {
		ui.Divider(c).Margin(4, 16).Background(colors.SidebarLine)
	} else {
		ui.Divider(c).Background(colors.SidebarLine)
	}
	hostSlot := ui.Column(c)
	if !a.glassAppearance() {
		hostSlot.Grow(1)
	}
	hostSlot.Children(func() {
		a.hostList(c)
	})
}

func (a *App) hostList(c *ui.Context) {
	if a.Section != SectionHosts {
		ui.Box(c).Grow(1)
		return
	}

	hosts := a.VisibleHosts()
	list := ui.Column(c).FillWidth().Padding(8).Gap(2)
	if !a.glassAppearance() {
		list.FillHeight()
	}
	list.Children(func() {
		if len(hosts) == 0 {
			ui.Column(c).Fill().Center().Padding(24).Children(func() {
				if len(a.Hosts) == 0 {
					ui.Text(c, a.T("No saved hosts")).Bold()
					ui.Text(c, a.T("Add a host to get started.")).FontSize(12).TextColor(c.Theme().TextMuted)
				} else {
					ui.Text(c, a.T("No hosts found")).Bold()
					ui.Text(c, a.T("Try another name or group.")).FontSize(12).TextColor(c.Theme().TextMuted)
				}
			})
			return
		}
		for _, host := range hosts {
			a.hostRow(c, host)
		}
	})
}

func (a *App) hostRow(c *ui.Context, host domain.Host) {
	selected := a.Selected == host.ID
	row := ui.ButtonBase(c.Key(host.ID)).Label(host.Label).Padding(10, 9).Radius(7).FocusRingOffset(-2)
	if selected || row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	row.Children(func() {
		ui.Row(c).Fill().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(30, 30).Radius(8).Background(c.Theme().Surface).Children(func() {
				ui.Icon(c, iconTerminal).FontSize(15).TextColor(c.Theme().TextMuted)
			})
			ui.Column(c).Grow(1).Children(func() {
				ui.Text(c, host.Label).SingleLine()
				ui.Text(c, host.Address()).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
			})
		})
	})
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(a.T("Open")).Chosen() {
			a.OpenHost(host)
		}
		if m.Item(a.T("Edit")).Chosen() {
			a.EditHost(host.ID)
		}
		m.Separator()
		if m.Item(a.T("Delete")).Chosen() {
			a.DeleteHost(host.ID)
		}
	})
	if row.Clicked() {
		a.Selected = host.ID
		a.OpenHost(host)
	}
}

func (a *App) hostEditorView(c *ui.Context, colors theme.Palette) {
	title := "Add host"
	if a.editingHost != "" {
		title = "Edit host"
	}
	ui.Column(c).Fill().Background(colors.Panel).Children(func() {
		ui.Row(c).Padding(14, 18).Gap(8).Children(func() {
			ui.Text(c, a.T(title)).FontSize(20).Bold()
			ui.Spacer(c)
			if ui.Button(c, a.T("Cancel")).Clicked() {
				a.CancelHostEditor()
			}
			if a.mobile == nil && ui.Button(c, a.T("Test connection")).Disabled(a.hostTesting || a.hostDraft.Hostname == "" || a.hostDraft.Protocol == domain.ProtocolLocal).Clicked() {
				a.TestHostDraft()
			}
			if ui.PrimaryButton(c, a.T("Save")).Clicked() {
				if err := a.SaveHostEditor(); err != nil {
					a.saveErr = err
				}
			}
		})
		ui.Divider(c).Background(c.Theme().Border)
		ui.Scroll(c).Grow(1).Padding(18).Children(func() {
			ui.Column(c).MaxWidth(560).Gap(12).Children(func() {
				a.field(c, "Label", &a.hostDraft.Label, "Production gateway")
				a.field(c, "Hostname", &a.hostDraft.Hostname, "server.example.net")
				a.field(c, "Username", &a.hostDraft.Username, "root")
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
					ui.Column(c).Grow(1).Children(func() {
						a.field(c, "Group", &a.hostDraft.Group, "Production")
					})
				})
				if a.mobile == nil {
					ui.Text(c, a.T("Protocol")).FontSize(12).TextColor(c.Theme().TextMuted)
					protocol := string(a.hostDraft.Protocol)
					if a.selectValue(c, &protocol, []string{"ssh", "local", "telnet", "serial", "mosh", "et"},
						[]string{"SSH", "Local terminal", "Telnet", "Serial", "Mosh", "ET"}, "Protocol").Changed() {
						if protocol != "ssh" {
							a.hostDraft.JumpHostID = ""
						}
						if protocol == "telnet" && a.hostDraft.Port == 22 {
							a.hostDraft.Port = 23
						}
					}
					a.hostDraft.Protocol = domain.Protocol(protocol)
				}
				if a.hostDraft.Protocol == domain.ProtocolSSH {
					a.jumpHostSelector(c)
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
				ui.Column(c).Children(func() {
					ui.Text(c, a.T("Keychain identity")).FontSize(12).TextColor(c.Theme().TextMuted)
					options := []string{a.T("None")}
					for _, key := range a.Keys {
						options = append(options, key.DisplayName())
					}
					display := a.T("None")
					for _, key := range a.Keys {
						if key.ID == a.hostDraft.IdentityFileID {
							display = key.DisplayName()
							break
						}
					}
					if display == a.T("None") {
						a.hostDraft.IdentityFileID = ""
					}
					selected := display
					ui.Select(c, &selected, options).Label(a.T("Keychain identity"))
					if selected != display {
						identity := ""
						if selected != a.T("None") {
							for _, key := range a.Keys {
								if key.DisplayName() == selected {
									identity = key.ID
									break
								}
							}
						}
						a.hostDraft.IdentityFileID = identity
					}
					for _, key := range a.Keys {
						if key.ID == a.hostDraft.IdentityFileID {
							ui.Text(c, key.DisplayName()).FontSize(11).TextColor(c.Theme().TextMuted)
						}
					}
				})
				ui.Column(c).Children(func() {
					ui.Text(c, a.T("Password")).FontSize(12).TextColor(c.Theme().TextMuted)
					ui.TextInput(c, &a.hostDraft.Password).Label(a.T("Password")).Password()
				})
				ui.Column(c).Children(func() {
					ui.Text(c, a.T("Private key")).FontSize(12).TextColor(c.Theme().TextMuted)
					ui.TextArea(c, &a.hostDraft.PrivateKey).Label(a.T("Private key")).Lines(4, 10).Font("monospace")
				})
				ui.Column(c).Children(func() {
					ui.Text(c, a.T("Key passphrase")).FontSize(12).TextColor(c.Theme().TextMuted)
					ui.TextInput(c, &a.hostDraft.Passphrase).Label(a.T("Key passphrase")).Password()
				})
				if a.saveErr != nil {
					ui.Text(c, a.T(a.saveErr.Error())).TextColor(c.Theme().Danger)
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

func (a *App) field(c *ui.Context, label string, value *string, placeholder string) {
	ui.Column(c).Children(func() {
		ui.Text(c, a.T(label)).FontSize(12).TextColor(c.Theme().TextMuted)
		ui.TextInput(c, value).Label(a.T(label)).Placeholder(a.T(placeholder))
	})
}

func (a *App) sessionTabs(c *ui.Context) {
	tabs := ui.ScrollHorizontal(c.Key("session-tabs")).Label(a.T("Terminal tabs")).Grow(1).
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
				selected := activeRoot == session.ID && a.Section == SectionHosts
				tab := ui.ButtonBase(c.Key("tab-"+session.ID)).Label(session.Title).Shrink(0).Padding(6, 9).Radius(6).FocusRingOffset(-2)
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
						ui.Icon(c, iconTerminal).FontSize(13).TextColor(c.Theme().TextMuted)
						ui.Text(c, session.Title).SingleLine().MaxWidth(180)
						if ui.ButtonBase(c).Label(a.T("Close %s", session.Title)).Tooltip(a.T("Close")).Size(20, 20).Radius(4).FocusRingOffset(-1).Children(func() {
							ui.Icon(c, iconClose).FontSize(11)
						}).Clicked() {
							a.CloseSession(session.ID)
						}
					})
				})
				tab.ContextMenu(func(m *ui.Menu) {
					target := a.fileManagerTabTarget(session.ID)
					a.fileManagerMenu(m, target)
					a.splitMenu(m, target)
					if a.defaultPluginActive(builtin.MarkdownID) && m.Item(a.T("Open Markdown")).Chosen() {
						a.SelectSession(session.ID)
						extra := a.extension(session.ID)
						extra.MarkdownAuto = false
						extra.MarkdownOpen = true
					}
					m.Separator()
					closePane := m.Item(a.T(shortcutLabel(domain.ShortcutClosePane)))
					if mods, key := shortcutKey(a.shortcuts()[domain.ShortcutClosePane]); key != ui.KeyUnknown {
						closePane.Shortcut(mods, key)
					}
					if closePane.Chosen() {
						a.closePane(target)
					}
					if m.Item(a.T("Close tab")).Chosen() {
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
	a.terminalPane(c, a.Active, colors, false)
}

func (a *App) sessionTerminal(c *ui.Context, colors theme.Palette, id string, autoFocus, compact bool) {
	session, ok := a.session(id)
	if !ok {
		a.emptyWorkSurface(c, colors)
		return
	}
	surface := ui.Column(c).Fill().Background(colors.Panel)
	surface.Children(func() {
		ui.Row(c).Padding(7, 10).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, session.Title).Bold().SingleLine().Shrink(1)
			ui.Badge(c, a.sessionStatusLabel(session))
			ui.Spacer(c)
			monitorButton := ui.Button(c, a.T("System resources")).Shrink(0).KeepFocus()
			a.shortcutHint(monitorButton, a.T("System resources"), domain.ShortcutMonitor)
			if monitorButton.Clicked() {
				a.toggleSessionMonitor(id)
			}
			a.terminalPluginButtons(c, id, compact)
			if compact {
				if ui.ButtonBase(c).Label(a.T("Split %s right", session.Title)).Padding(2, 6).Radius(4).Children(func() {
					ui.Text(c, a.T("Split →")).FontSize(10)
				}).Clicked() {
					a.SplitSession(session.ID, domain.SplitVertical)
				}
				if ui.ButtonBase(c).Label(a.T("Split %s down", session.Title)).Padding(2, 6).Radius(4).Children(func() {
					ui.Text(c, a.T("Split ↓")).FontSize(10)
				}).Clicked() {
					a.SplitSession(session.ID, domain.SplitHorizontal)
				}
			}
			if !session.Local && session.Status != domain.SessionClosed {
				if ui.Button(c, "SFTP").Clicked() {
					a.OpenSFTP(session.HostID)
				}
			}
		})
		ui.Divider(c).Background(c.Theme().Border)
		if pane := a.fileManagers[id]; pane != nil {
			ui.SplitPercent(c.Key("file-manager-dock-"+id), &pane.panelPercent,
				func() { a.fileManagerView(c, id, colors) },
				func() {
					content := ui.Column(c.Key("file-manager-terminal-" + id)).Fill().MinWidth(0).MinHeight(0)
					content.Children(func() { a.sessionTerminalContent(c, content, id, autoFocus, compact) })
				},
			).Fill().MinWidth(0).MinHeight(0).SplitReset(50)
			return
		}
		a.sessionTerminalContent(c, surface, id, autoFocus, compact)
	})
}

func (a *App) sessionTerminalContent(c *ui.Context, surface ui.Element, id string, autoFocus, compact bool) {
	session, ok := a.session(id)
	if !ok {
		return
	}
	a.terminalExtensionViews(c, id, compact)
	if extra := a.terminalExtensions[id]; extra != nil && extra.MarkdownAuto && extra.MarkdownOpen &&
		extra.Markdown != nil && a.defaultPluginActive(builtin.MarkdownID) {
		// Rendered Markdown has no terminal input, but its pane still
		// needs a keyboard target for pane navigation and toggles.
		a.terminalFocus(surface.Focusable().FocusRing(false), id, autoFocus)
		return
	}
	term := a.terminals[session.ID]
	if term == nil {
		ui.Column(c).Fill().Center().Children(func() {
			ui.Icon(c, iconTerminal).FontSize(24).TextColor(c.Theme().TextMuted)
			if session.Error != "" {
				ui.Text(c, a.T("Connection failed")).Bold()
				ui.Text(c, a.T(session.Error)).TextColor(c.Theme().Danger).TextAlign(ui.Center).MaxWidth(560)
			} else {
				ui.Text(c, a.T("Connecting...")).TextColor(c.Theme().TextMuted)
			}
		})
		// Connecting and failed panes also participate in keyboard
		// navigation while their PTY is not available.
		a.terminalFocus(surface.Focusable().FocusRing(false), id, autoFocus)
		return
	}
	view := desktopTerminalView(c, term).Fill()
	a.terminalFocus(view, id, autoFocus)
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
		ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
			ui.Scroll(c).Width(420).Padding(10).Children(func() {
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
									a.sftpSelected = entry.Path
									a.sftpSelectedDir = true
									a.SFTPDownload()
								}
							} else if m.Item(a.T("Download")).Chosen() {
								a.sftpSelected = entry.Path
								a.sftpSelectedDir = false
								a.SFTPDownload()
							}
						})
						if row.Clicked() {
							a.SFTPOpen(entry)
						}
					}
				})
			})
			ui.Divider(c).Background(c.Theme().Border)
			ui.Scroll(c).Grow(1).Padding(14).Children(func() {
				if a.sftpSelected == "" {
					ui.Column(c).FillWidth().Gap(6).Children(func() {
						ui.Text(c, a.T("No file selected")).Bold()
						ui.Text(c, a.T("Choose a file to preview it here.")).FontSize(12).TextColor(c.Theme().TextMuted)
					})
					return
				}
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, path.Base(a.sftpSelected)).FontSize(12).Bold().SingleLine().Grow(1)
					if ui.Button(c, a.T("Download")).Clicked() {
						a.SFTPDownload()
					}
				})
				ui.Divider(c).Background(c.Theme().Border)
				ui.Text(c, a.sftpPreview).Font("monospace").FontSize(12).Selectable()
			})
		})
		transfers := a.Transfers()
		if len(transfers) > 0 {
			ui.Divider(c).Background(c.Theme().Border)
			ui.Row(c).Padding(5, 14).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.T("Transfers")).FontSize(11).Bold()
				ui.Spacer(c)
				if ui.ButtonBase(c).Label(a.T("Clear finished transfers")).Padding(3, 8).Radius(5).Children(func() {
					ui.Text(c, a.T("Clear finished")).FontSize(11)
				}).Clicked() {
					a.ClearFinishedTransfers()
				}
			})
			ui.Scroll(c).Height(132).Padding(4, 14).Children(func() {
				ui.Column(c).Gap(4).Children(func() {
					for i := len(transfers) - 1; i >= 0 && i >= len(transfers)-8; i-- {
						transfer := transfers[i]
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, transfer.Label()).FontSize(11).SingleLine().Width(180)
							ui.Progress(c, transfer.Fraction()).Grow(1)
							status := string(transfer.Status)
							if transfer.Status == domain.TransferFailed && transfer.Error != "" {
								status = "Failed"
							}
							ui.Text(c, a.T(status)).FontSize(11).TextColor(transferColor(c, transfer.Status)).Width(58)
							if transfer.Active() {
								if ui.ButtonBase(c).Label(a.T("Cancel %s", transfer.Label())).Size(22, 22).Radius(4).Children(func() {
									ui.Icon(c, iconClose).FontSize(10)
								}).Clicked() {
									a.CancelTransfer(transfer.ID)
								}
							} else if transfer.Retryable() {
								if ui.ButtonBase(c).Label(a.T("Retry %s", transfer.Label())).Size(26, 22).Radius(4).Children(func() {
									ui.Text(c, a.T("Retry")).FontSize(10)
								}).Clicked() {
									a.RetryTransfer(transfer.ID)
								}
							}
						})
					}
				})
			})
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

func (a *App) statusBar(c *ui.Context, colors theme.Palette) {
	ui.Row(c).Height(26).Padding(0, 10).Background(colors.Status).AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.T("Native preview")).FontSize(11).TextColor(c.Theme().TextMuted)
		ui.Spacer(c)
		if session, ok := a.activeSession(); ok {
			if ui.ButtonBase(c).Label(a.T("Split right")).Padding(2, 6).Radius(4).Children(func() {
				ui.Text(c, a.T("Split →")).FontSize(11)
			}).Clicked() {
				a.SplitSession(session.ID, domain.SplitVertical)
			}
			if ui.ButtonBase(c).Label(a.T("Split down")).Padding(2, 6).Radius(4).Children(func() {
				ui.Text(c, a.T("Split ↓")).FontSize(11)
			}).Clicked() {
				a.SplitSession(session.ID, domain.SplitHorizontal)
			}
		}
		label := "AI"
		if a.AIOpen() {
			label = "Hide AI"
		}
		if ui.ButtonBase(c).Label(a.T(label)).Padding(2, 6).Radius(4).Children(func() {
			ui.Text(c, a.T(label)).FontSize(11)
		}).Clicked() {
			a.ToggleAI()
		}
		if a.saveErr != nil {
			ui.Text(c, a.T("State not saved")).FontSize(11).TextColor(c.Theme().Danger).Tooltip(a.saveErr.Error())
		}
		if !a.notice.Empty() {
			ui.Text(c, a.notice.Text(a.Locale())).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
		}
		ui.Spacer(c)
		ui.Text(c, a.T("%d hosts", len(a.VisibleHosts()))).FontSize(11).TextColor(c.Theme().TextMuted)
	})
}

func (a *App) aiPanel(c *ui.Context, colors theme.Palette) {
	panel := ui.Column(c.Key("ai-panel")).Width(360).Background(colors.PanelRaised)
	a.panelIntro(c, panel)
	panel.Children(func() {
		ui.Row(c).Padding(10, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T("AI Agent")).Bold()
			ui.Spacer(c)
			if ui.ButtonBase(c).Label(a.T("Clear AI conversation")).Size(24, 24).Radius(5).Children(func() {
				ui.Text(c, a.T("Clear")).FontSize(10)
			}).Clicked() {
				a.aiMu.Lock()
				a.aiMessages = nil
				a.aiMu.Unlock()
			}
			if ui.ButtonBase(c).Label(a.T("Close AI")).Size(24, 24).Radius(5).Children(func() {
				ui.Icon(c, iconClose).FontSize(11)
			}).Clicked() {
				a.ToggleAI()
			}
		})
		ui.Divider(c).Background(c.Theme().Border)
		ui.Scroll(c).Grow(1).Padding(10).Children(func() {
			ui.Column(c).Gap(8).Children(func() {
				messages := a.AIMessages()
				if len(messages) == 0 {
					ui.Text(c, a.T("Ask about the open host, terminal output or SFTP files.")).FontSize(12).TextColor(c.Theme().TextMuted)
				}
				for _, message := range messages {
					switch message.Role {
					case "user":
						ui.Column(c).FillWidth().Padding(8).Radius(6).Background(c.Theme().Surface).Children(func() {
							ui.Text(c, message.Content).FontSize(12).Selectable()
						})
					case "assistant":
						if strings.TrimSpace(message.Content) != "" {
							ui.Column(c).FillWidth().Children(func() {
								ui.Text(c, a.T("Agent")).FontSize(10).Bold().TextColor(c.Theme().Accent)
								ui.Text(c, message.Content).FontSize(12).Selectable()
							})
						}
						for _, call := range message.ToolCalls {
							ui.Text(c, a.T("tool: %s", call.Function.Name)).FontSize(10).TextColor(c.Theme().TextMuted)
						}
					case "tool":
						content := message.Content
						if len(content) > 500 {
							content = content[:500] + "..."
						}
						ui.Text(c, content).Font("monospace").FontSize(10).TextColor(c.Theme().TextMuted).Selectable()
					}
				}
			})
		})
		ui.Divider(c).Background(c.Theme().Border)
		ui.Column(c).Padding(10).Gap(6).Children(func() {
			ui.TextArea(c, &a.aiPrompt).Label(a.T("AI prompt")).Lines(2, 5).Placeholder(a.T("Ask the agent..."))
			ui.Row(c).Gap(6).Children(func() {
				if a.AIRunning() {
					if ui.Button(c, a.T("Stop")).Clicked() {
						a.StopAIAgent()
					}
				} else if ui.PrimaryButton(c, a.T("Send")).Clicked() {
					a.SendAIPrompt()
				}
				ui.Spacer(c)
				if a.Settings.AIAPIKey == "" {
					ui.Text(c, a.T("Configure AI in Settings")).FontSize(10).TextColor(c.Theme().TextMuted)
				}
			})
		})
	})
}

func (a *App) activeSession() (domain.Session, bool) {
	return a.session(a.Active)
}

func sectionTitle(section Section) string {
	switch section {
	case SectionKeychain:
		return "Keychain"
	case SectionSnippets:
		return "Snippets"
	case SectionPorts:
		return "Port Forwarding"
	case SectionKnownHosts:
		return "Known Hosts"
	case SectionStorage:
		return "Storage"
	case SectionSettings:
		return "Settings"
	case SectionPlugins:
		return "Plugins"
	default:
		return "Hosts"
	}
}

func parseSection(value string) Section {
	switch Section(value) {
	case SectionHosts, SectionKeychain, SectionSnippets, SectionPorts, SectionKnownHosts, SectionSettings, SectionStorage:
		return Section(value)
	default:
		return SectionHosts
	}
}
