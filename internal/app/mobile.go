package app

import (
	"fmt"
	"image/color"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netdog/internal/brand"
	"netdog/internal/domain"
	"netdog/internal/mobileterm"
	"netdog/internal/theme"
)

type mobilePage uint8

const (
	mobileServices mobilePage = iota
	mobileHosts
	mobileSessions
	mobileSettings
)

type mobileDestination struct {
	page  mobilePage
	title string
	icon  *ui.SVG
}

func mobileDestinations(wide bool) []mobileDestination {
	destinations := []mobileDestination{{mobileServices, "Services", iconPlug}}
	if !wide {
		destinations = append(destinations, mobileDestination{mobileHosts, "Hosts", iconHosts})
	}
	return append(destinations, mobileDestination{mobileSessions, "Sessions", iconTerminal},
		mobileDestination{mobileSettings, "Settings", iconSettings})
}

func (a *App) mobileDetailPage(wide bool) mobilePage {
	if wide && a.mobile.page == mobileHosts {
		return mobileSessions
	}
	return a.mobile.page
}

type mobileWorkspace struct {
	apple        bool
	glass        *mobileGlass
	page         mobilePage
	deleteHost   string
	startupError string
	terminals    map[string]*mobileTerminal
}

type mobileTerminal struct {
	session    *mobileterm.Session
	input      string
	focusInput bool
	masked     bool
	ctrl       bool
	offset     int
	history    int
	drag       float32
}

func (a *App) MobileWindowOptions(platform string) mygo.WindowOptions {
	a.Section = SectionServices
	a.mobile = &mobileWorkspace{
		apple:     platform == "ios",
		terminals: make(map[string]*mobileTerminal),
	}
	if a.mobile.apple {
		a.mobile.glass = newMobileGlass()
	}
	return mygo.WindowOptions{Title: brand.Name, Width: 420, Height: 800, Content: ui.View(a.View)}
}

func (a *App) SetMobileStartupError(message string) {
	a.mobile.startupError = message
	if a.Window != nil {
		a.Window.Invalidate()
	}
}

func (m *mobileWorkspace) close(id string) {
	if term := m.terminals[id]; term != nil {
		delete(m.terminals, id)
		term.session.Close()
	}
}

func (a *App) attachMobileTerminal(id string, conn *sshPTY) {
	a.attachMobileStream(id, conn, func(err error) {
		delete(a.sessionConns, id)
		a.closeSSHSession(id)
		a.setSessionStatus(id, domain.SessionClosed)
		if err != nil {
			a.setSessionError(id, err.Error())
		}
	})
}

func (a *App) attachMobileStream(id string, conn mobileterm.Connection, ended func(error)) {
	term := &mobileTerminal{}
	term.session = mobileterm.New(conn, a.Settings.ScrollbackLines, a.refresh, func(err error) {
		a.update(func() {
			if a.mobile.terminals[id] != term {
				return
			}
			term.input = ""
			ended(err)
		})
	})
	a.mobile.terminals[id] = term
	if _, console := a.proxmox.consoles[id]; !console {
		a.watchTerminalExtensions(id, term.session, term.session.OutputRows)
	}
}

func (a *App) mobileView(c *ui.Context) {
	a.ApplyAppearance()
	a.Dark = c.Theme().Dark
	appTheme, colors := a.appearanceWithPreferences(a.Dark, c.Preferences())
	c.SetTheme(appTheme)
	c.Root().Background(appTheme.Background)
	width, _ := c.Size()
	_, right, _, left := c.SafeArea()
	wide := a.mobile.apple && width-left-right >= 740
	a.mobileKeyboardShortcuts(c)
	if a.desktopImmersive() {
		if session, ok := a.session(a.Active); ok {
			a.remoteDesktopView(c, session)
			return
		}
	}
	// MyGo already pads the root for system bars and the software keyboard.
	shell := ui.Column(c).Fill()
	showPage := func(section Section, draw func()) {
		// The native add-host material keeps its screen position on iOS.
		navigationPage(c, shell, section, section != SectionKnownHosts || !a.mobileGlassEnabled(), draw)
	}
	shell.Children(func() {
		switch {
		case a.Section == SectionDatabase:
			showPage(SectionDatabase, func() { a.databaseView(c, colors, true) })
		case a.Section == SectionProxmox:
			showPage(SectionProxmox, func() { a.proxmoxView(c, true) })
		case a.Section == SectionPersistentSSH:
			showPage(SectionPersistentSSH, func() { a.persistentSSHView(c, true) })
		case a.hostEditor && a.mobile.deleteHost != "" && a.mobile.deleteHost == a.editingHost:
			id := a.mobile.deleteHost
			ui.Column(c).Fill().Center().Padding(16).Gap(12).Children(func() {
				ui.Text(c, a.T("Delete host")).FontSize(20).Bold()
				ui.Text(c, a.hostDraft.Label)
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c, a.T("Cancel")).Height(44).Clicked() {
						a.mobile.deleteHost = ""
					}
					if ui.PrimaryButton(c, a.T("Confirm deletion")).Height(44).Clicked() {
						a.CancelHostEditor()
						a.DeleteHost(id)
					}
				})
			})
		case a.hostEditor:
			a.hostEditorView(c, colors)
		case a.Section == SectionVNC:
			showPage(SectionVNC, func() { a.vncPage(c, colors) })
		case a.keyEditor:
			a.keyEditorView(c, colors)
		default:
			if a.mobile.startupError != "" {
				ui.Text(c, a.T(a.mobile.startupError)).TextColor(c.Theme().Danger).Padding(6, 12)
			}
			// Keep the detail container's identity as the window resizes so the
			// active terminal and its keyboard focus survive column changes.
			body := ui.Column(c).Grow(1).Basis(0).MinHeight(0).FillWidth()
			if wide {
				body.Row()
			}
			body.Children(func() {
				if wide {
					ui.Column(c.Key("sidebar")).Width(264).Shrink(0).FillHeight().Background(colors.Sidebar).Children(func() {
						a.mobileHostsView(c, true, colors, colors.Sidebar)
						if !a.mobileGlassEnabled() {
							a.mobileNavigation(c, true)
						}
					})
					ui.Box(c.Key("sidebar-divider")).Width(1).Shrink(0).FillHeight().Background(c.Theme().Border)
				}
				ui.Column(c.Key("detail")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).FillHeight().Children(func() {
					page := a.mobileDetailPage(wide)
					ui.Box(c.Key(page)).Grow(1).Basis(0).FillWidth().MinHeight(0).Children(func() {
						switch page {
						case mobileServices:
							showPage(SectionServices, func() { a.servicesPage(c, colors) })
						case mobileHosts:
							showPage(SectionKnownHosts, func() { a.mobileHostsView(c, false, colors, appTheme.Background) })
						case mobileSessions:
							showPage("", func() { a.mobileSessionsView(c, colors, wide) })
						case mobileSettings:
							showPage(SectionSettings, func() { a.mobileSettingsView(c) })
						}
					})
				})
			})
			if !wide {
				if a.mobileGlassEnabled() {
					a.mobileGlassNavigation(c, false, appTheme.Background)
				} else {
					a.mobileNavigation(c, false)
				}
			}
		}
	})
	a.reconcileMonitor()
}

func (a *App) mobileNavigation(c *ui.Context, wide bool) {
	ui.Divider(c)
	ui.Row(c).Padding(6, 12).Gap(8).Children(func() {
		for _, dest := range mobileDestinations(wide) {
			button := ui.Button(c.Key(dest.page), a.T(dest.title)).Grow(1).MinWidth(0).Height(44)
			if dest.page == a.mobileDetailPage(wide) {
				button.Background(c.Theme().Surface)
			}
			navigationSelectionMotion(c, button)
			if button.Clicked() {
				a.showMobilePage(dest.page)
			}
		}
	})
}

func (a *App) showMobilePage(page mobilePage) {
	a.mobile.page = page
	a.settingsOutput = false
	a.settingsTelemetry = false
	if page != mobileSessions {
		a.monitorOpen = false
	}
	switch page {
	case mobileServices:
		a.Section = SectionServices
	case mobileHosts, mobileSessions:
		a.Section = SectionHosts
	}
	if page == mobileSessions {
		a.pendingTerminalFocus = a.Active
	}
}

func (a *App) mobileHostsView(c *ui.Context, wide bool, colors theme.Palette, background ui.Color) {
	ui.Column(c).Grow(1).Basis(0).FillWidth().MinHeight(0).Padding(12).Gap(10).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T("Known Hosts")).FontSize(24).Bold().Grow(1)
			a.mobileAddHost(c, background)
		})
		if wide && a.mobileGlassEnabled() {
			a.mobileGlassNavigation(c, true, background)
		}
		ui.TextInput(c, &a.Query).Placeholder(a.T("Search hosts")).Label(a.T("Search hosts")).FillWidth()
		ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
			a.sshConfigImportButton(c, true)
			a.connectionGroupButton(c, SectionKnownHosts, domain.ConnectionRef{})
		})
		if !a.notice.Empty() {
			ui.Text(c, a.notice.Text(a.Locale())).TextColor(c.Theme().TextMuted)
		}
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				var hosts []domain.Host
				for _, host := range a.visibleHosts(false) {
					if host.Protocol == domain.ProtocolSSH || host.Protocol.IsRemoteDesktop() {
						hosts = append(hosts, host)
					}
				}
				if len(hosts) == 0 {
					ui.Text(c, a.T("No hosts found")).TextColor(c.Theme().TextMuted)
				}
				a.groupedHostRows(c, colors, hosts)
			})
		})
	})
}

func (a *App) mobileHostRow(c *ui.Context, host domain.Host) {
	ui.Row(c.Key(host.ID)).Gap(8).FillWidth().Children(func() {
		icon := savedHostIcon(host)
		button := ui.ButtonBase(c).Label(host.Label).Grow(1).MinWidth(0).MinHeight(52).Padding(8)
		if icon.path != nil {
			button.Description(a.T(icon.label))
		}
		if button.Children(func() {
			ui.Row(c).AlignItems(ui.Center).FillWidth().MinWidth(0).Gap(8).Children(func() {
				hostIconBadge(c, icon)
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, host.Label).Bold().SingleLine()
					address := host.Hostname
					if host.Protocol.IsRemoteDesktop() {
						address = strings.ToUpper(string(host.Protocol)) + " · " + host.Address()
					}
					ui.Text(c, address).SingleLine().FontSize(12).TextColor(c.Theme().TextMuted)
				})
			})
		}).Clicked() {
			a.openHost(host, false)
		}
		ui.PopoverMenuButton(c, "…", func(m *ui.Menu) {
			if host.Protocol == domain.ProtocolSSH {
				if m.Item(a.T("Open persistent SSH session")).Chosen() {
					a.openHost(host, true)
				}
				if m.Item(a.T("Run persistent task")).Chosen() {
					a.beginPersistentTask(host)
				}
				if m.Item(a.T("Find persistent sessions")).Chosen() {
					a.findRemotePersistentSSH(host)
				}
				if isProxmoxHost(host) && m.Item(a.T("Open Proxmox panel")).Chosen() {
					a.openProxmoxHost(host)
				}
				if m.Item(a.T("Redetect host system")).Chosen() {
					a.redetectHostOS(host)
				}
			}
			if m.Item(a.T("Edit")).Chosen() {
				a.EditHost(host.ID)
			}
			if m.Item(a.T("Change group…")).Chosen() {
				a.openConnectionGroupDialog(savedHostSection(host), hostConnectionRef(host))
			}
		}).Label(a.T("Connection options for %s", host.Label)).Height(52).Shrink(0)
	})
}

func (a *App) mobileSessionsView(c *ui.Context, colors theme.Palette, wide bool) {
	ui.Column(c).Fill().Children(func() {
		session, active := a.session(a.Active)
		if !active {
			ui.Column(c).Fill().Center().Gap(12).Children(func() {
				ui.Text(c, a.T("No active sessions")).TextColor(c.Theme().TextMuted)
				if !wide && ui.Button(c, a.T("Hosts")).Height(44).Clicked() {
					a.showMobilePage(mobileHosts)
				}
			})
			return
		}
		ui.Row(c).Gap(8).Padding(6, 12).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, sessionTabIcon(session)).FontSize(16).Shrink(0)
			ui.Box(c).Size(8, 8).Shrink(0).Radius(4).Background(sessionTabStatusColor(c.Theme(), session))
			title := session.TabTitle()
			ui.PopoverMenuButton(c.Key("session-picker"), title, func(m *ui.Menu) {
				counts := make(map[string]int, len(a.Sessions))
				for _, tab := range a.Sessions {
					counts[tab.TabTitle()]++
				}
				for i, tab := range a.Sessions {
					label := tab.TabTitle()
					if counts[label] > 1 {
						label = fmt.Sprintf("%d. %s", i+1, label)
					}
					if m.Item(label).ID(tab.ID).Subtitle(a.sessionStatusLabel(tab)).Radio(tab.ID == session.ID).Chosen() {
						a.SelectSession(tab.ID)
					}
				}
				m.Separator()
				if m.Item(a.T("Rename tab…")).ID("rename-tab").Chosen() {
					a.tabRename = &tabRenameDialog{id: session.ID, name: title}
				}
			}).Label(a.T("Switch session")).Description(title + " · " + a.sessionStatusLabel(session)).
				Grow(1).MinWidth(0).Height(44).Justify(ui.SpaceBetween)
			if ui.Button(c, a.T("Close session")).Height(44).Disabled(!a.canCloseSession(session.ID)).Clicked() {
				a.CloseSession(session.ID)
				c.Invalidate()
			}
		})
		if a.Active != session.ID {
			return
		}
		if _, exists := a.session(session.ID); !exists {
			return
		}
		width, _ := c.Size()
		_, right, _, left := c.SafeArea()
		width -= left + right
		if wide {
			width -= 265
		}
		if a.connectionSessionView(c, session, width) {
			return
		}
		if a.sshConnectionView(c, session, colors, false) {
			return
		}
		a.sshReconnectStatus(c, session)
		a.persistentSSHBadge(c, session.ID)
		if a.monitorOpen {
			a.monitorPanel(c, a.Active, colors)
			return
		}
		if a.mobileFilesView(c, session.ID) {
			return
		}
		ui.Row(c).Padding(2, 12, 6, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.sessionStatusLabel(session)).FontSize(12).Grow(1)
			if session.Status == domain.SessionConnected {
				if ui.Button(c, "SFTP").Height(40).Clicked() {
					a.openFileManager(session.ID)
				}
				if ui.Button(c, a.T("System resources")).Height(40).Clicked() {
					a.ToggleMonitor()
				}
			}
			a.terminalHighlightButton(c, session.ID)
		})
		if session.Error != "" && a.sshSessions[session.ID] == nil {
			ui.Text(c, a.T(session.Error)).TextColor(c.Theme().Danger).Padding(8, 12)
		}
		if term := a.mobile.terminals[session.ID]; term != nil {
			a.mobileTerminalView(c.Key(session.ID), session.ID, term, session.Status == domain.SessionConnected)
		}
	})
}

func (a *App) mobileSettingsView(c *ui.Context) {
	if a.settingsTelemetry {
		a.terminalTelemetrySettingsPage(c, c.Theme().Background)
		return
	}
	if a.settingsOutput {
		a.terminalOutputSettingsPage(c, c.Theme().Background)
		return
	}
	ui.Scroll(c).Fill().Children(func() {
		page := ui.Column(c).FillWidth().Padding(14).Gap(12)
		introPose(c, page, ui.Pose{X: -8, Fade: 0.10}, settingsPageIntroDuration)
		page.Children(func() {
			ui.Text(c, a.T("Settings")).FontSize(24).Bold()
			if a.mobile.glass != nil {
				ui.Row(c.Key("mobile-ui-style")).Gap(8).AlignItems(ui.Center).Children(func() {
					enabled := a.mobileGlassEnabled()
					label := a.T("Liquid Glass")
					ui.Text(c, label).Grow(1)
					if ui.Switch(c, &enabled).Label(a.T("Use Liquid Glass")).Changed() {
						style := domain.UIStyleClassic
						if enabled {
							style = domain.UIStyleAuto
						}
						_ = a.SetUIStyle(style)
					}
				})
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.T("Language")).Grow(1)
				language := a.Settings.Language
				if a.selectValue(c, &language, []string{domain.LanguageSystem, domain.LanguageEnglish, domain.LanguageChinese},
					[]string{"System", "English", "简体中文"}, "Language").Changed() {
					_ = a.SetLanguage(language)
				}
			})
			a.colorSchemeSetting(c.Key("color-scheme"))
			a.fileManagerModeSetting(c)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				enabled := !a.Settings.FilePreviewDisabled
				ui.Text(c, a.T("Enable file previews")).Grow(1)
				if ui.Switch(c, &enabled).Label(a.T("Enable file previews")).Changed() {
					_ = a.SetFilePreviewEnabled(enabled)
				}
			})
			a.sshReconnectSettings(c)
			ui.Text(c, a.T("Terminal")).FontSize(13).Bold()
			a.terminalHighlightSettings(c)
			a.terminalOutputSetting(c)
			a.terminalTelemetrySetting(c)
			if a.saveErr != nil {
				ui.Text(c, a.saveErr.Error()).FontSize(12).TextColor(c.Theme().Danger)
			}
			ui.Divider(c)
			ui.Row(c).Gap(8).Children(func() {
				ui.Text(c, a.T("Keychain")).Bold().Grow(1)
				if ui.Button(c, a.T("Add key")).Height(44).Clicked() {
					a.BeginNewKey()
				}
			})
			for _, key := range a.Keys {
				ui.Row(c.Key(key.ID)).AlignItems(ui.Center).Gap(8).Children(func() {
					a.keySummary(c, key)
					a.privateKeyViewButton(c, key)
					if ui.Button(c, a.T("Edit")).Height(44).Clicked() {
						a.EditKey(key.ID)
					}
				})
			}
		})
	})
}

func (a *App) mobileTerminalView(c *ui.Context, id string, term *mobileTerminal, connected bool) {
	font := float32(max(10, min(24, a.Settings.TerminalFontSize)))
	lh := font * 1.26
	label := a.T("SSH terminal")
	_, console := a.proxmox.consoles[id]
	if console {
		label = a.T("LXC terminal")
	}
	a.terminalViewport(c, id, func() {
		surface := ui.ButtonBase(c.Key("command-terminal")).Fill().Padding(0).Clip().Label(label)
		if connected && a.mobile.apple {
			a.mobileTerminalInput(c, surface, id, term, lh)
		}
		if _, h, ok := surface.Dragged(); ok {
			term.drag += h
			step := int(term.drag / lh)
			term.offset = max(0, min(term.history, term.offset+step))
			term.drag -= float32(step) * lh
		}
		drawMobileTerminal(surface, term.session, font, connected, func() int { return term.offset }, func(frame mobileterm.Frame) {
			term.history, term.offset = frame.History, frame.Offset
		}, a.terminalInlineLookup(id))
	})
	if !console {
		a.terminalMarkdownPanel(c, id, true)
		if extra := a.terminalExtensions[id]; extra != nil && extra.Markdown != nil && !extra.MarkdownOpen &&
			!extra.rawOutput && !a.Settings.TerminalOutputDisabled && ui.Button(c, a.T("Show rendered Markdown")).Clicked() {
			extra.MarkdownOpen = true
		}
		a.terminalHighlightView(c, id, connected, true, func(command string) {
			term.session.TypeText(command)
			term.session.Key(mobileterm.Enter, 0)
			term.ctrl, term.offset = false, 0
		})
	}
	if !connected {
		return
	}
	a.mobileTerminalKeyboard(c, id, term)
}

func drawMobileTerminal(surface ui.Element, terminal *mobileterm.Session, font float32, connected bool,
	offset func() int, update func(mobileterm.Frame), lookup func(any) (inlineOutputRow, bool)) {
	lh := font * 1.26
	surface.Draw(func(p *ui.Painter, r ui.Rect) {
		span := ui.Span{Text: "M", Font: "monospace", Size: font}
		cw, _ := p.MeasureText(0, span)
		if cw <= 0 || r.W < cw || r.H < lh {
			return
		}
		r.X, r.Y, r.W, r.H = r.X+4, r.Y+4, r.W-8, r.H-8
		if connected {
			terminal.Resize(int(r.W/cw), int(r.H/lh))
		}
		scroll := 0
		if offset != nil {
			scroll = offset()
		}
		frame := terminal.Frame(scroll)
		if update != nil {
			update(frame)
		}
		fg, bg := mobileColor(frame.FG, ui.Hex("#e5e7eb")), mobileColor(frame.BG, ui.Hex("#101218"))
		p.Fill(ui.Rect{X: r.X - 4, Y: r.Y - 4, W: r.W + 8, H: r.H + 8}, bg, 0)
		for y, line := range frame.Lines {
			if lookup != nil && y < len(frame.RowIDs) && frame.RowIDs[y] != nil {
				if format, ok := lookup(frame.RowIDs[y]); ok {
					var raw strings.Builder
					col := 0
					for _, run := range line {
						raw.WriteString(strings.Repeat(" ", max(0, run.Col-col)))
						raw.WriteString(run.Text)
						col = run.Col + run.Width
					}
					box := ui.Rect{X: r.X, Y: r.Y + float32(y)*lh, W: r.W, H: lh}
					if drawInlineOutput(p, box, font, ui.Font{Family: "monospace", Size: font, Weight: 400}, fg, bg, raw.String(), format) {
						continue
					}
				}
			}
			for i := 0; i < len(line); {
				run := line[i]
				x, lineY := r.X+float32(run.Col)*cw, r.Y+float32(y)*lh
				var text strings.Builder
				text.WriteString(run.Text)
				width := run.Width
				i++
				for ; i < len(line); i++ {
					next := line[i]
					if next.Col != run.Col+width || next.FG != run.FG || next.BG != run.BG || next.Bold != run.Bold || next.Italic != run.Italic || next.Underline != run.Underline {
						break
					}
					// Paint wide graphemes separately, since fallbacks can have
					// different advances than two monospace cells.
					if run.Width != 1 || next.Width != 1 {
						break
					}
					width += next.Width
					text.WriteString(next.Text)
				}
				if run.BG != nil {
					p.Fill(ui.Rect{X: x, Y: lineY, W: float32(width) * cw, H: lh}, mobileColor(run.BG, bg), 0)
				}
				weight := 400
				if run.Bold {
					weight = 700
				}
				p.RichText(x, lineY, 0, ui.Span{Text: text.String(), Font: span.Font, Size: font, Weight: weight,
					Color: mobileColor(run.FG, fg), Italic: run.Italic, Underline: run.Underline, Features: "-liga,-calt"})
			}
		}
		if connected && frame.CursorVisible {
			p.Fill(ui.Rect{X: r.X + float32(frame.CursorX)*cw, Y: r.Y + float32(frame.CursorY+1)*lh - 2, W: cw, H: 2}, fg, 0)
		}
	})
}

func (a *App) mobileTerminalKeyboard(c *ui.Context, id string, term *mobileTerminal) {
	ui.Row(c).Padding(4, 8).Gap(4).Children(func() {
		if ui.Button(c, "Ctrl").KeepFocus().Height(42).Clicked() {
			term.ctrl = !term.ctrl
		}
		for _, key := range []struct {
			label string
			code  rune
		}{{"Esc", mobileterm.Escape}, {"Tab", mobileterm.Tab}, {"←", mobileterm.Left}, {"↑", mobileterm.Up}, {"↓", mobileterm.Down}, {"→", mobileterm.Right}} {
			if ui.Button(c.Key(key.code), key.label).KeepFocus().MinWidth(30).PaddingX(6).Height(42).Grow(1).Clicked() {
				var mods mobileterm.Modifiers
				if term.ctrl {
					mods = mobileterm.Ctrl
				}
				term.session.Key(key.code, mods)
				term.ctrl = false
				term.offset = 0
			}
		}
		if extra := a.terminalExtensions[id]; extra != nil && !a.Settings.TerminalOutputDisabled && (extra.rawOutput || len(extra.inline.rows) != 0 || extra.inline.progressID != nil) {
			label := "Show original terminal"
			if extra.rawOutput {
				label = "Show formatted command output"
			}
			if ui.ButtonBase(c).Label(a.T(label)).Tooltip(a.T(label)).KeepFocus().Size(36, 42).Children(func() {
				ui.Icon(c, iconTerminal).FontSize(16)
			}).Clicked() {
				a.toggleTerminalOutput(id)
			}
		}
	})
	if a.mobile.apple {
		return
	}
	ui.Row(c).Padding(4, 8).Gap(5).AlignItems(ui.Center).Children(func() {
		label := a.T("Terminal input")
		if term.ctrl {
			label = a.T("Ctrl + key")
		}
		input := ui.TextInput(c, &term.input).Label(label).Placeholder(label).Autocorrect(false).Grow(1).MinWidth(0).Height(44)
		if term.focusInput {
			term.focusInput = false
			input.Focus(ui.FocusOptions{PreventScroll: true})
			a.pendingTerminalFocus = ""
		}
		if term.masked {
			input.Password()
		}
		send := ui.Button(c, a.T("Send")).KeepFocus().Height(44).Clicked()
		if input.Submitted() || send {
			if term.ctrl {
				for _, key := range strings.ToLower(term.input) {
					term.session.Key(key, mobileterm.Ctrl)
					break
				}
			} else {
				if term.input != "" {
					term.session.Text(term.input)
				}
				if !send {
					term.session.Key(mobileterm.Enter, 0)
				}
			}
			term.input, term.ctrl, term.offset = "", false, 0
		}
		if ui.Button(c, "↵").Label(a.T("Enter")).KeepFocus().Height(44).Clicked() {
			term.session.Key(mobileterm.Enter, 0)
			term.offset = 0
		}
		if ui.Button(c, "•••").Label(a.T("Mask terminal input")).KeepFocus().Height(44).Clicked() {
			term.masked = !term.masked
		}
	})
}

func mobileColor(value color.Color, fallback ui.Color) ui.Color {
	if value == nil {
		return fallback
	}
	r, g, b, _ := value.RGBA()
	return ui.RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
}
