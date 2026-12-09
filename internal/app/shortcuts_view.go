package app

import (
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	"netdog/internal/theme"
)

type shortcutEditor struct {
	Open     bool
	Action   domain.ShortcutAction
	Binding  domain.Shortcut
	Recorded bool
	Focus    ui.Handle
}

func (a *App) shortcutsPage(c *ui.Context, colors theme.Palette) {
	ui.Scroll(c.Key("shortcuts-scroll")).Fill().Background(a.appCanvas(c, colors.Panel)).Children(func() {
		page := ui.Column(c).MaxWidth(800).FillWidth().Padding(28).Gap(16)
		a.backgroundForm(c, page, colors.Panel)
		page.Children(func() {
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.T("Keyboard shortcuts")).FontSize(24).Bold().Grow(1)
				if ui.Button(c, a.T("Back to settings")).Clicked() {
					a.settingsShortcuts = false
					a.shortcutError = i18n.Message{}
				}
			})
			ui.Text(c, a.T("Click a shortcut to record your keys. Changes are saved immediately on this device.")).
				FontSize(12).TextColor(c.Theme().TextMuted)
			ui.Text(c, a.T("Terminal actions use the focused pane. Split, focus or swap panes in any direction to arrange your workspace.")).
				FontSize(12).TextColor(c.Theme().TextMuted)
			ui.Divider(c).Background(c.Theme().Border)
			bindings := domain.ConfiguredShortcuts(a.Settings.Shortcuts, a.windowPlatform)
			effective := a.shortcuts()
			for _, definition := range domain.ShortcutDefinitions() {
				action, label := definition.Action, a.T(definition.Label)
				ui.Column(c.Key("shortcut-row-" + string(action))).FillWidth().Gap(8).Children(func() {
					ui.Text(c, label).Bold().FontSize(13)
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						if ui.Button(c, a.shortcutText(bindings[action])).
							Label(a.T("Edit shortcut for %s", label)).Grow(1).Clicked() {
							a.shortcutEdit = shortcutEditor{Open: true, Action: action, Binding: bindings[action]}
							a.shortcutError = i18n.Message{}
						}
						if ui.Button(c, a.T("Disable")).Label(a.T("Disable shortcut for %s", label)).
							Disabled(bindings[action].Key == "").Clicked() {
							a.setShortcut(action, domain.Shortcut{}, false)
						}
						_, custom := a.Settings.Shortcuts[action]
						if ui.Button(c, a.T("Reset")).Label(a.T("Reset shortcut for %s", label)).
							Disabled(!custom).Clicked() {
							a.setShortcut(action, domain.Shortcut{}, true)
						}
					})
					if !a.shortcutEdit.Open && !a.shortcutError.Empty() && a.shortcutErrorAction == action {
						ui.Text(c, a.shortcutError.Text(a.Locale())).FontSize(12).TextColor(c.Theme().Danger)
					} else if conflict := a.shortcutConflict(action, bindings[action]); !conflict.Empty() {
						ui.Text(c, conflict.Text(a.Locale())).FontSize(12).TextColor(c.Theme().Danger)
					}
					if bindings[action].Key != "" && effective[action].Key == "" {
						ui.Text(c, a.T("This shortcut is inactive until its conflict is resolved.")).
							FontSize(12).TextColor(c.Theme().Danger)
					}
				})
			}
			ui.Divider(c).Background(c.Theme().Border)
			if !a.shortcutError.Empty() && !a.shortcutEdit.Open && a.shortcutErrorAction == "" {
				ui.Text(c, a.shortcutError.Text(a.Locale())).TextColor(c.Theme().Danger)
			}
			if ui.Button(c, a.T("Restore all default shortcuts")).Clicked() {
				a.resetShortcuts()
			}
			ui.Text(c, a.T("Sidebar shortcuts work throughout the app. Terminal shortcuts work on the terminal page without capturing keys in the host search box.")).
				FontSize(11).TextColor(c.Theme().TextMuted)
		})
	})
	a.shortcutEditorView(c)
}

func (a *App) shortcutEditorView(c *ui.Context) {
	editor := &a.shortcutEdit
	dialog := ui.Modal(c.Key("shortcut-editor"), &editor.Open, func() {
		ui.Column(c).Width(420).Gap(14).Children(func() {
			ui.Text(c, a.T("Edit shortcut")).FontSize(20).Bold()
			ui.Text(c, a.T(shortcutLabel(editor.Action))).Bold()
			ui.Text(c, a.T("Current shortcut: %s", a.shortcutText(
				domain.ConfiguredShortcuts(a.Settings.Shortcuts, a.windowPlatform)[editor.Action]))).
				FontSize(12).TextColor(c.Theme().TextMuted)
			ui.Text(c, a.T("Press your key combination. Escape cancels; Backspace or Delete clears it.")).
				FontSize(12).TextColor(c.Theme().TextMuted)
			text := a.T("Press a shortcut…")
			if editor.Recorded {
				text = a.shortcutText(editor.Binding)
			}
			recorder := ui.Box(c.Key("shortcut-recorder")).Label(a.T("Shortcut recorder")).FillWidth().Height(64).
				Background(c.Theme().Surface).Border(1, c.Theme().Border).Radius(8).
				Center().Focusable().AutoFocus().Bind(&editor.Focus).InputMethod(false).HandleInput(a.recordShortcut).
				Children(func() {
					ui.Text(c, text).FontSize(16).SingleLine()
				})
			conflict := a.shortcutConflict(editor.Action, editor.Binding)
			if recorder.Shortcut(0, ui.KeyEnter) && !c.ShortcutRepeated() && editor.Recorded && conflict.Empty() {
				if a.setShortcut(editor.Action, editor.Binding, false) {
					editor.Open = false
				}
			}
			if editor.Recorded && !conflict.Empty() {
				ui.Text(c, conflict.Text(a.Locale())).FontSize(12).TextColor(c.Theme().Danger)
			}
			if !a.shortcutError.Empty() {
				ui.Text(c, a.shortcutError.Text(a.Locale())).FontSize(12).TextColor(c.Theme().Danger)
			}
			ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("Cancel")).Clicked() {
					editor.Open = false
					a.shortcutError = i18n.Message{}
				}
				if ui.PrimaryButton(c, a.T("Save shortcut")).Disabled(!editor.Recorded || !conflict.Empty()).Clicked() {
					if a.setShortcut(editor.Action, editor.Binding, false) {
						editor.Open = false
					}
				}
			})
		})
	})
	dialog.Label(a.T("Edit shortcut"))
	if dialog.Dismissed() {
		a.shortcutError = i18n.Message{}
	}
}

func (a *App) recordShortcut(ev ui.InputEvent) bool {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	if ev.Kind != ui.InputKeyDown {
		if ev.Kind == ui.InputCommand {
			a.shortcutEdit.Recorded = false
			if label := shortcutCommandLabel(ev.Text); label != "" {
				a.shortcutError = i18n.M("This key combination is reserved for %s.", a.T(label))
			} else {
				a.shortcutError = i18n.M("This key combination is reserved by the system or an application menu.")
			}
		}
		return ev.Kind == ui.InputText || ev.Kind == ui.InputCompose || ev.Kind == ui.InputCommand
	}
	if ev.Repeat {
		return true
	}
	if ev.Key == ui.KeyTab && ev.Mods&(ui.Ctrl|ui.Alt|ui.Super) == 0 {
		return false // Keep keyboard access to the dialog's Save/Cancel buttons.
	}
	if ev.Key == ui.KeyEscape && ev.Mods == 0 {
		a.shortcutEdit.Open = false
		a.shortcutError = i18n.Message{}
		return true
	}
	if ev.Mods == 0 && (ev.Key == ui.KeyBackspace || ev.Key == ui.KeyDelete) {
		a.shortcutEdit.Binding, a.shortcutEdit.Recorded = domain.Shortcut{}, true
		a.shortcutError = i18n.Message{}
		return true
	}
	key := ev.Key
	if key == ui.KeyUnknown {
		key = ev.PhysicalKey
	}
	name := shortcutKeys[key]
	if name == "" {
		return true // A modifier pressed by itself is not a combination.
	}
	binding := domain.Shortcut{
		Key: name, Ctrl: ev.Mods&ui.Ctrl != 0, Alt: ev.Mods&ui.Alt != 0,
		Shift: ev.Mods&ui.Shift != 0, Super: ev.Mods&ui.Super != 0,
	}
	if normalized, valid := domain.NormalizeShortcut(binding); valid {
		a.shortcutEdit.Binding, a.shortcutEdit.Recorded = normalized, true
		a.shortcutError = i18n.Message{}
	} else {
		a.shortcutEdit.Recorded = false
		a.shortcutError = i18n.M("Use Ctrl, Alt, Command or Super with a key, or use F1–F12.")
	}
	return true
}

// Native edit menus can deliver a command instead of the original key event.
// Keep the operation identifiable even when the platform omits its key codes.
func shortcutCommandLabel(command string) string {
	switch command {
	case "copy":
		return "Copy"
	case "cut":
		return "Cut"
	case "paste":
		return "Paste"
	case "pasteAndMatchStyle":
		return "Paste and match style"
	case "selectAll":
		return "Select all"
	case "undo":
		return "Undo"
	case "redo":
		return "Redo"
	case "delete":
		return "Delete"
	}
	return ""
}
