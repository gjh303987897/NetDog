package app

import (
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/mobileterm"
)

func (a *App) mobileFilesView(c *ui.Context, id string) bool {
	pane := a.fileManagers[id]
	if pane == nil {
		return false
	}
	if locale := a.Locale(); pane.locale != locale {
		pane.locale = locale
		pane.session.Refresh()
	}
	ui.Column(c.Key("mobile-files-" + id)).Grow(1).Basis(0).FillWidth().MinHeight(0).Children(func() {
		ui.Row(c).FillWidth().Wrap().Padding(6, 12).Gap(6).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
			label := "Back to terminal"
			if pane.previewOpen || pane.transfersOpen {
				label = "Back to files"
			}
			if ui.Button(c, a.T(label)).Height(44).Clicked() {
				if pane.previewOpen {
					a.setFileManagerPreview(id, pane, false)
				} else if pane.transfersOpen {
					pane.transfersOpen = false
				} else {
					a.dismissFileManager(id)
				}
			}
			if !pane.previewOpen && !pane.transfersOpen {
				ui.Row(c.Key("file-manager-toolbar")).Wrap().MinWidth(0).MaxWidthPercent(100).
					Gap(6).Shrink(0).Children(func() { a.fileManagerToolbar(c, id, pane, 44, true) })
			}
		})
		graphical := a.Settings.ResolvedFileManagerMode(true) == domain.FileManagerGraphical
		fileManagerBody(c, pane, graphical, func() {
			if pane.previewOpen {
				ui.Box(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
					a.fileManagerPreviewView(c, pane, func() { a.setFileManagerPreview(id, pane, false) })
				})
				return
			}
			if pane.transfersOpen {
				a.transferList(c, pane.transferRoute, 0, "")
				return
			}
			if !graphical {
				a.mobileFileManagerTerminal(c, pane)
			} else {
				a.graphicalFilesView(c, id, pane, true)
			}
		})
	})
	return true
}

func (a *App) mobileFileManagerTerminal(c *ui.Context, pane *fileManagerPane) {
	if pane.mobileTerm == nil {
		return
	}
	state := pane.session.Snapshot()
	surface := ui.ButtonBase(c.Key("file-terminal")).Grow(1).MinHeight(0).FillWidth().
		Padding(0).Clip().Label(a.T("File manager terminal"))
	drawMobileTerminal(surface, pane.mobileTerm, a.mobileTerminalFont(20), a.Settings.TerminalFont == domain.TerminalFontInter, true, nil, nil, nil, nil)
	if a.fileManagerPrompt(c, pane, state) {
		return
	}
	if a.mobile.apple {
		surface.TextCaret(ui.Rect{X: 4, Y: 4, W: 1, H: 16}).Autocorrect(false).
			Capitalize(ui.CapitalizeNone).HandleInput(func(event ui.InputEvent) bool {
			switch event.Kind {
			case ui.InputText:
				pane.mobileTerm.TypeText(fileManagerCommandText(event.Text))
				return true
			case ui.InputCompose:
				return true
			case ui.InputKeyDown:
				if text, ok := mobileKeySequence(event); ok {
					pane.mobileTerm.TypeText(text)
					return true
				}
				if key := mobileNavigationKey(event.Key); key != 0 && event.Mods == 0 {
					pane.mobileTerm.Key(key, 0)
					return true
				}
			}
			return false
		})
	}
	ui.Row(c).Padding(4, 8).Gap(4).FillWidth().Children(func() {
		for _, key := range []struct {
			symbol, label string
			native        ui.Key
			vt            rune
		}{
			{"←", "Parent directory", ui.KeyLeft, mobileterm.Left},
			{"↑", "Move up", ui.KeyUp, mobileterm.Up},
			{"↓", "Move down", ui.KeyDown, mobileterm.Down},
			{"✓", "Toggle selection", ui.KeySpace, ' '},
			{"↵", "Open", ui.KeyEnter, mobileterm.Enter},
			{"?", "File manager keyboard shortcuts", ui.KeyUnknown, '?'},
			{"Esc", "Escape", ui.KeyEscape, mobileterm.Escape},
		} {
			pressed := key.native != ui.KeyUnknown && surface.Shortcut(0, key.native)
			if ui.Button(c.Key(key.symbol), key.symbol).Label(a.T(key.label)).PaddingX(3).
				Height(44).MinWidth(0).Grow(1).KeepFocus().Clicked() || pressed {
				pane.mobileTerm.Key(key.vt, 0)
			}
		}
	})
	ui.Row(c).Padding(4, 8).Gap(6).FillWidth().Children(func() {
		value := &pane.graphical.terminalIn
		label := a.T("File manager commands")
		input := ui.TextInput(c, value).Label(label).Placeholder(label).Autocorrect(false).
			Capitalize(ui.CapitalizeNone).FillWidth().Grow(1).MinWidth(0).Height(44)
		if ui.Button(c, a.T("Send")).Height(44).Clicked() || input.Submitted() {
			keys := fileManagerCommandText(*value)
			if keys != "" {
				pane.mobileTerm.TypeText(keys)
			}
			*value = ""
		}
	})
}

func fileManagerCommandText(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}
