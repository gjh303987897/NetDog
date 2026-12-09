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

func (a *App) mobileView(c *ui.Context, colors theme.Palette) (bottomNavigationHeight float32) {
	width, _ := c.Size()
	_, right, _, left := c.SafeArea()
	wide := a.mobile.apple && width-left-right >= 740
	a.mobileKeyboardShortcuts(c)
	if a.desktopImmersive() {
		if session, ok := a.session(a.Active); ok {
			a.remoteDesktopView(c, session)
			return 0
		}
	}
	// MyGo already pads the root for system bars and the software keyboard.
	shell := ui.Column(c).Fill()
	if a.appBackgroundVisible(c) {
		a.drawAppBackground(c, shell, colors.Panel)
	}
	showPage := func(section Section, draw func()) {
		// The native add-host material keeps its screen position on iOS.
		navigationPage(c, shell, section, section != SectionKnownHosts || !a.mobileGlassEnabled(), draw)
	}
	shell.Children(func() {
		switch {
		case a.Section == SectionDatabase:
			showPage(SectionDatabase, func() { a.databaseView(c, colors, true) })
		case a.Section == SectionProxmox:
			showPage(SectionProxmox, func() { a.proxmoxView(c, colors, true) })
		case a.Section == SectionPersistentSSH:
			showPage(SectionPersistentSSH, func() { a.persistentSSHView(c, colors) })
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
		case a.Section == SectionKeychain && a.mobile.page != mobileSettings:
			showPage(SectionKeychain, func() { a.keychainPage(c, colors) })
		case a.keyEditor && a.Section != SectionKeychain:
			a.keyEditorView(c, colors)
		default:
			// Keep the detail container's identity as the window resizes so the
			// active terminal and its keyboard focus survive column changes.
			body := ui.Column(c).Grow(1).Basis(0).MinHeight(0).FillWidth()
			if wide {
				body.Row()
			}
			body.Children(func() {
				if wide {
					ui.Column(c.Key("sidebar")).Width(264).Shrink(0).FillHeight().
						Background(a.navigationFill(c, colors.Sidebar)).Children(func() {
						a.mobileHostsSidebar(c, colors.Sidebar)
						if !a.mobileGlassEnabled() {
							a.mobileNavigation(c, true)
						}
					})
					ui.Box(c.Key("sidebar-divider")).Width(1).Shrink(0).FillHeight().Background(c.Theme().Border)
				}
				ui.Column(c.Key("detail")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).FillHeight().Children(func() {
					page := a.mobileDetailPage(wide)
					ui.Box(c.Key(page)).Grow(1).Basis(0).FillWidth().MinHeight(0).Children(func() {
						if a.Section == SectionHostFingerprints {
							showPage(SectionHostFingerprints, func() { a.hostFingerprintView(c, colors) })
							return
						}
						switch page {
						case mobileServices:
							showPage(SectionServices, func() { a.servicesPage(c, colors) })
						case mobileHosts:
							showPage(SectionKnownHosts, func() { a.knownHostsPage(c, colors) })
						case mobileSessions:
							showPage("", func() { a.mobileSessionsView(c, colors, wide) })
						case mobileSettings:
							showPage(SectionSettings, func() { a.mobileSettingsView(c, colors) })
						}
					})
				})
			})
			if !wide {
				if a.mobileGlassEnabled() {
					bottomNavigationHeight = 66
					a.mobileGlassNavigation(c, false, c.Theme().Background)
				} else {
					bottomNavigationHeight = 57
					a.mobileNavigation(c, false)
				}
			}
		}
	})
	a.reconcileMonitor()
	return bottomNavigationHeight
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
	a.terminalBackground.settings = false
	if page != mobileSessions {
		a.monitorOpen = false
	}
	switch page {
	case mobileServices:
		a.Section = SectionServices
	case mobileSettings:
		a.Section = SectionSettings
	case mobileHosts, mobileSessions:
		a.Section = SectionHosts
	}
	if page == mobileSessions {
		a.pendingTerminalFocus = a.Active
	}
}

func (a *App) mobileHostsSidebar(c *ui.Context, background ui.Color) {
	ui.Column(c).Grow(1).Basis(0).FillWidth().MinHeight(0).Padding(12).Gap(10).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T("Known Hosts")).FontSize(24).Bold().Grow(1)
			a.mobileAddHost(c, background)
		})
		if a.mobileGlassEnabled() {
			a.mobileGlassNavigation(c, true, background)
		}
		connectionSearchField(c.Key("search-hosts"), a.T("Search hosts"), &a.Query, a.connectionToolbarHeight()).FillWidth()
		ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
			a.connectionGroupButton(c.Key("groups"), SectionKnownHosts, domain.ConnectionRef{})
			a.sshConfigImportButton(c.Key("import"))
			a.hostFingerprintButton(c.Key("fingerprints"), a.connectionToolbarHeight())
		})
		ui.Scroll(c).Fill().TrackScroll(a.connectionListScroll("Hosts sidebar")).Children(func() {
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				hosts := a.visibleHosts(false)
				if len(hosts) == 0 {
					ui.Text(c, a.T("No hosts found")).TextColor(c.Theme().TextMuted)
				}
				drawGroupedConnections(a, c, hosts, strings.TrimSpace(a.Query) != "", func(host domain.Host) string {
					return a.connectionGroups.Name(hostConnectionRef(host), host.Group)
				}, connectionRows[domain.Host], a.mobileHostRow)
			})
		})
	})
}

func (a *App) mobileHostRow(c *ui.Context, host domain.Host) {
	ui.Row(c.Key(host.ID)).Gap(8).FillWidth().Children(func() {
		icon := savedHostIcon(host)
		button := ui.ButtonBase(c).Label(host.Label).Grow(1).MinWidth(0).MinHeight(52).Padding(8)
		a.highlightEditedConnection(c, button, host.ID)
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
			a.hostConnectionActions(m, host)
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
			ui.Icon(c, a.sessionTabIcon(session)).FontSize(16).Shrink(0)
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
				a.terminalEncodingMenu(m, session.ID)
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
		a.persistentSSHBadge(c, session.ID)
		if a.monitorOpen {
			a.monitorPanel(c, a.Active, colors)
			return
		}
		if a.mobileFilesView(c, session.ID) {
			return
		}
		ui.Row(c).MinHeight(48).Padding(2, 12, 6, 12).Gap(8).AlignItems(ui.Center).Children(func() {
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
		} else {
			a.sshReconnectStatus(c, session)
		}
	})
}

func (a *App) mobileSettingsView(c *ui.Context, colors theme.Palette) {
	a.settingsNavigation(c, colors, c.Theme().Background, func() { a.mobileSettingsMainPage(c, colors) })
}

func (a *App) mobileSettingsMainPage(c *ui.Context, colors theme.Palette) {
	ui.Scroll(c.Key("settings-scroll")).Fill().TrackScroll(&a.settingsScroll).Children(func() {
		page := ui.Column(c).FillWidth().Padding(14).Gap(12)
		a.backgroundForm(c, page, c.Theme().Background)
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
			ui.Column(c.Key("mobile-appearance")).FillWidth().Gap(6).Children(func() {
				a.appearanceModeSetting(c)
			})
			a.fontSettings(c)
			a.colorSchemeSetting(c.Key("color-scheme"), colors.PanelRaised)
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
			a.terminalBackgroundSetting(c)
			a.terminalHighlightSettings(c)
			a.terminalOutputSetting(c)
			a.terminalTelemetrySetting(c)
			ui.Divider(c)
			if ui.Button(c, a.T("Keychain")).MinHeight(44).Clicked() {
				a.Section = SectionKeychain
				c.Invalidate()
			}
		})
	})
}

func (a *App) mobileTerminalView(c *ui.Context, id string, term *mobileTerminal, connected bool) {
	font := a.mobileTerminalFont(24)
	lh := font.Size * 1.26
	label := a.T("SSH terminal")
	_, console := a.proxmox.consoles[id]
	if console {
		label = a.T("LXC terminal")
	}
	backdrop := a.terminalBackdrop(c.Theme().Dark, c.Preferences().HighContrast)
	if a.appBackgroundVisible(c) {
		backdrop.windowBounds = appBackgroundBounds(c)
	}
	terminalViewport(c, func() {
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
		drawMobileTerminal(surface, term.session, font, a.Settings.TerminalFont == domain.TerminalFontInter, connected, func() int { return term.offset }, func(frame mobileterm.Frame) {
			term.history, term.offset = frame.History, frame.Offset
		}, a.terminalInlineLookup(id), &backdrop)
		a.terminalConnectionOverlay(c, id)
		if tab, ok := a.session(id); ok {
			a.sshReconnectStatus(c, tab)
		}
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

func (a *App) mobileTerminalFont(maxSize float32) ui.Font {
	return ui.Font{Family: terminalFontFamily(a.Settings.TerminalFont), Size: min(maxSize, max(10, a.Settings.TerminalFontSize)), Weight: 400}
}

func drawMobileTerminal(surface ui.Element, terminal *mobileterm.Session, font ui.Font, proportional, connected bool,
	offset func() int, update func(mobileterm.Frame), lookup func(any) (inlineOutputRow, bool), backdrop *terminalBackdrop) {
	lh := font.Size * 1.26
	var palette *ui.Theme
	if backdrop != nil {
		palette = terminalBackdropPalette(backdrop.dark)
	}
	surface.Draw(func(p *ui.Painter, r ui.Rect) {
		span := ui.Span{Text: "M", Font: font.Family, Size: font.Size, Weight: font.Weight}
		cw, _ := p.MeasureText(0, span)
		if proportional {
			span.Text = "W"
			wide, _ := p.MeasureText(0, span)
			cw = max(cw, wide)
		}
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
		var frame mobileterm.Frame
		if palette != nil {
			rgba := func(c ui.Color) color.RGBA { return color.RGBA{R: c.R, G: c.G, B: c.B, A: 255} }
			frame = terminal.FrameWithColors(scroll, rgba(palette.Text), rgba(palette.Background))
		} else {
			frame = terminal.Frame(scroll)
		}
		if update != nil {
			update(frame)
		}
		fg, bg := mobileColor(frame.FG, ui.Hex("#e5e7eb")), mobileColor(frame.BG, ui.Hex("#101218"))
		bounds := ui.Rect{X: r.X - 4, Y: r.Y - 4, W: r.W + 8, H: r.H + 8}
		if backdrop != nil && frame.DefaultBG && !frame.Alternate {
			backdrop.paint(p, bounds, bounds, bg, fg)
		} else {
			p.Fill(bounds, bg, 0)
		}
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
					if drawInlineOutput(p, box, font.Size, font, fg, bg, raw.String(), format) {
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
				for ; !proportional && i < len(line); i++ {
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
				cell := ui.Span{Text: text.String(), Font: span.Font, Size: font.Size, Weight: weight,
					Color: mobileColor(run.FG, fg), Italic: run.Italic, Underline: run.Underline, Features: "-liga,-calt"}
				if proportional {
					room := float32(width) * cw
					advance, _ := p.MeasureText(0, cell)
					if advance > room && room > 0 {
						cell.Size *= room / advance
						lineY += (font.Size - cell.Size) / 2
						advance = room
					}
					x += max(0, room-advance) / 2
				}
				p.RichText(x, lineY, 0, cell)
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
