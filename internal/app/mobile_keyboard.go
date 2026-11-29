package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/mobileterm"
)

func (a *App) mobileKeyboardShortcuts(c *ui.Context) {
	if a.hostEditor || a.keyEditor || a.sshClose != nil || a.sshConfigImport != nil ||
		a.database.closeID != "" || a.tabRename != nil || a.persistentSSH.draft != nil ||
		a.Section == SectionPersistentSSH || a.mobile.page == mobileSettings {
		return
	}
	platform := "android"
	if a.mobile.apple {
		platform = "darwin"
		for i := range min(len(a.Sessions), 9) {
			if c.Shortcut(ui.Super, ui.Key1+ui.Key(i)) && !c.ShortcutRepeated() {
				a.SelectSession(a.Sessions[i].ID)
				return
			}
		}
	}
	session, ok := a.session(a.Active)
	if !ok || a.mobile.page != mobileSessions || a.Section != SectionHosts {
		return
	}
	bindings := domain.EffectiveShortcuts(a.Settings.Shortcuts, platform)
	pressed := func(action domain.ShortcutAction) bool {
		mods, key := shortcutKey(bindings[action])
		// Reserve Control and ordinary typing for the terminal. Command+1…9
		// belong to the session switcher and Command+V is paste.
		if key == ui.KeyUnknown || a.mobile.apple && mods&ui.Super == 0 {
			return false
		}
		if mods == ui.Super && (key == ui.KeyV || key >= ui.Key1 && key <= ui.Key9) {
			return false
		}
		return c.Shortcut(mods, key) && !c.ShortcutRepeated()
	}
	if session.IsTerminal() && a.mobile.terminals[session.ID] != nil &&
		!a.monitorOpen && a.fileManagers[session.ID] == nil && !a.Settings.TerminalOutputDisabled &&
		pressed(domain.ShortcutTerminalOutput) {
		a.toggleTerminalOutput(session.ID)
		return
	}
	if !a.mobile.apple {
		return
	}
	switch {
	case pressed(domain.ShortcutClosePane):
		if a.fileManagers[session.ID] != nil && !a.monitorOpen {
			a.dismissFileManager(session.ID)
			return
		}
		a.CloseSession(session.ID)
		a.pendingTerminalFocus = a.Active
	case session.IsTerminal() && session.Status == domain.SessionConnected && pressed(domain.ShortcutFileManager):
		a.monitorOpen = false
		a.toggleFileManager(session.ID)
	case session.IsTerminal() && session.Status == domain.SessionConnected && pressed(domain.ShortcutMonitor):
		a.ToggleMonitor()
	}
}

func (a *App) mobileTerminalInput(c *ui.Context, surface ui.Element, id string, term *mobileTerminal, lineHeight float32) {
	services := c.Services()
	surface.TextCaret(ui.Rect{X: 4, Y: 4, W: 1, H: lineHeight}).
		Autocorrect(false).Capitalize(ui.CapitalizeNone).HandleInput(func(ev ui.InputEvent) bool {
		return term.handleKeyboardInput(ev, services.ReadClipboard, lineHeight)
	})
	if a.pendingTerminalFocus == id {
		surface.Focus(ui.FocusOptions{PreventScroll: true})
		a.pendingTerminalFocus = ""
	}
}

func (term *mobileTerminal) handleKeyboardInput(ev ui.InputEvent, clipboard func() string, lineHeight float32) bool {
	switch ev.Kind {
	case ui.InputKeyDown:
		if ev.Mods == ui.Super && ev.Key == ui.KeyV {
			if !ev.Repeat {
				term.paste(clipboard())
			}
			return true
		}
		if text, ok := mobileKeySequence(ev); ok {
			term.session.TypeText(text)
		} else if code := mobileNavigationKey(ev.Key); code != 0 && ev.Mods&ui.Super == 0 {
			var mods mobileterm.Modifiers
			if ev.Mods&ui.Alt != 0 {
				mods |= mobileterm.Alt
			}
			term.session.Key(code, mods)
		} else {
			// UIKit supplies plain text and composed characters separately.
			return false
		}
	case ui.InputText:
		if term.ctrl {
			text := strings.ToLower(ev.Text)
			if len(text) == 1 && text[0] >= 'a' && text[0] <= 'z' {
				term.session.Key(rune(text[0]), mobileterm.Ctrl)
			}
		} else {
			term.session.TypeText(ev.Text)
		}
	case ui.InputCompose:
		// Only committed characters enter the PTY.
		return true
	case ui.InputCommand:
		if ev.Text != "paste" {
			return false
		}
		term.paste(clipboard())
		return true
	case ui.InputScroll:
		term.drag -= ev.DY
		step := int(term.drag / lineHeight)
		term.offset = max(0, min(term.history, term.offset+step))
		term.drag -= float32(step) * lineHeight
		return true
	default:
		return false
	}
	term.ctrl, term.offset = false, 0
	return true
}

func (term *mobileTerminal) paste(text string) {
	if text != "" {
		term.session.Text(text)
		term.ctrl, term.offset = false, 0
	}
}

func mobileKeySequence(ev ui.InputEvent) (string, bool) {
	if ev.Mods&ui.Super != 0 {
		return "", false
	}
	if ev.Mods&ui.Ctrl != 0 && ev.Key >= ui.KeyA && ev.Key <= ui.KeyZ {
		prefix := ""
		if ev.Mods&ui.Alt != 0 {
			prefix = "\x1b"
		}
		return prefix + string(rune(ev.Key-ui.KeyA+1)), true
	}
	if ev.Mods == ui.Ctrl && ev.Key == ui.KeySpace {
		return "\x00", true
	}
	if ev.Mods == ui.Shift && ev.Key == ui.KeyTab {
		return "\x1b[Z", true
	}
	return "", false
}

func mobileNavigationKey(key ui.Key) rune {
	switch key {
	case ui.KeyEnter:
		return mobileterm.Enter
	case ui.KeyEscape:
		return mobileterm.Escape
	case ui.KeyTab:
		return mobileterm.Tab
	case ui.KeyBackspace:
		return mobileterm.Backspace
	case ui.KeyDelete:
		return mobileterm.Delete
	case ui.KeyHome:
		return mobileterm.Home
	case ui.KeyEnd:
		return mobileterm.End
	case ui.KeyPageUp:
		return mobileterm.PageUp
	case ui.KeyPageDown:
		return mobileterm.PageDown
	case ui.KeyLeft:
		return mobileterm.Left
	case ui.KeyRight:
		return mobileterm.Right
	case ui.KeyUp:
		return mobileterm.Up
	case ui.KeyDown:
		return mobileterm.Down
	default:
		return 0
	}
}
