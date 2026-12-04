package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/i18n"
)

var shortcutKeys = func() map[ui.Key]string {
	keys := map[ui.Key]string{
		ui.KeyEnter: "Enter", ui.KeyTab: "Tab", ui.KeySpace: "Space",
		ui.KeyBackspace: "Backspace", ui.KeyDelete: "Delete", ui.KeyInsert: "Insert",
		ui.KeyHome: "Home", ui.KeyEnd: "End", ui.KeyPageUp: "PageUp", ui.KeyPageDown: "PageDown",
		ui.KeyLeft: "Left", ui.KeyRight: "Right", ui.KeyUp: "Up", ui.KeyDown: "Down",
		ui.KeyMinus: "Minus", ui.KeyEqual: "Equal", ui.KeyComma: "Comma", ui.KeyPeriod: "Period",
		ui.KeySlash: "Slash", ui.KeySemicolon: "Semicolon", ui.KeyQuote: "Quote",
		ui.KeyBracketLeft: "BracketLeft", ui.KeyBracketRight: "BracketRight",
		ui.KeyBackslash: "Backslash", ui.KeyBackquote: "Backquote",
	}
	for n := range 26 {
		keys[ui.KeyA+ui.Key(n)] = string(rune('A' + n))
	}
	for n := range 10 {
		keys[ui.Key0+ui.Key(n)] = strconv.Itoa(n)
	}
	for n := range 12 {
		keys[ui.KeyF1+ui.Key(n)] = "F" + strconv.Itoa(n+1)
	}
	return keys
}()

func shortcutKey(binding domain.Shortcut) (ui.Modifiers, ui.Key) {
	var mods ui.Modifiers
	if binding.Ctrl {
		mods |= ui.Ctrl
	}
	if binding.Alt {
		mods |= ui.Alt
	}
	if binding.Shift {
		mods |= ui.Shift
	}
	if binding.Super {
		mods |= ui.Super
	}
	for key, name := range shortcutKeys {
		if binding.Key == name {
			return mods, key
		}
	}
	return mods, ui.KeyUnknown
}

func (a *App) shortcuts() map[domain.ShortcutAction]domain.Shortcut {
	return domain.EffectiveShortcuts(a.Settings.Shortcuts, a.windowPlatform)
}

func (a *App) shortcutText(binding domain.Shortcut) string {
	if binding.Key == "" {
		return a.T("Not assigned")
	}
	var parts []string
	if binding.Ctrl {
		parts = append(parts, "Ctrl")
	}
	if binding.Alt {
		name := "Alt"
		if a.macAppearance() {
			name = "Option"
		}
		parts = append(parts, name)
	}
	if binding.Shift {
		parts = append(parts, "Shift")
	}
	if binding.Super {
		name := "Super"
		switch a.windowPlatform {
		case "darwin":
			name = "Command"
		case "windows":
			name = "Win"
		}
		parts = append(parts, name)
	}
	key := binding.Key
	if label, ok := map[string]string{
		"Left": "←", "Right": "→", "Up": "↑", "Down": "↓",
		"Minus": "-", "Equal": "=", "Comma": ",", "Period": ".", "Slash": "/",
		"Semicolon": ";", "Quote": "'", "BracketLeft": "[", "BracketRight": "]",
		"Backslash": "\\", "Backquote": "`",
	}[key]; ok {
		key = label
	}
	return strings.Join(append(parts, key), " + ")
}

func shortcutLabel(action domain.ShortcutAction) string {
	for _, definition := range domain.ShortcutDefinitions() {
		if definition.Action == action {
			return definition.Label
		}
	}
	return string(action)
}

func (a *App) windowShortcuts(c *ui.Context) {
	if a.shortcutEdit.Open && (a.Section != SectionSettings || !a.settingsShortcuts) {
		// Native menus, deep links and the control bridge can navigate while
		// a drawn dialog is open. A hidden recorder must not retain the keys.
		a.shortcutEdit.Open = false
		a.shortcutError = i18n.Message{}
	}
	// The recorder owns every key until it is dismissed.
	if a.shortcutEdit.Open || a.sshClose != nil || a.sshConfigImport != nil || a.persistentSSH.draft != nil ||
		a.database.closeID != "" || a.tabRename != nil {
		return
	}
	bindings := a.shortcuts()
	if mods, key := shortcutKey(bindings[domain.ShortcutSidebar]); key != ui.KeyUnknown &&
		c.Shortcut(mods, key) && !c.ShortcutRepeated() {
		_ = a.ToggleSidebar()
	}
	if a.Section == SectionHosts && !a.hostEditor && !a.sftpOpen {
		// A database or PVE tab can close even if focus is still in the title bar.
		if session, ok := a.session(a.Active); ok && session.Kind != "" {
			if mods, key := shortcutKey(bindings[domain.ShortcutClosePane]); key != ui.KeyUnknown &&
				c.Shortcut(mods, key) && !c.ShortcutRepeated() {
				a.CloseSession(session.ID)
				return
			}
		}
	}
	if (a.Section == SectionHosts && !a.hostEditor && !a.sftpOpen) || a.Section == SectionServices || a.Section == SectionKnownHosts {
		if mods, key := shortcutKey(bindings[domain.ShortcutNewTerminal]); key != ui.KeyUnknown &&
			c.Shortcut(mods, key) && !c.ShortcutRepeated() {
			a.OpenLocalTerminal()
		}
	}
}

func (a *App) terminalShortcuts(c *ui.Context, surface ui.Element) {
	if a.shortcutEdit.Open || a.sshClose != nil || a.sshConfigImport != nil || a.persistentSSH.draft != nil ||
		a.database.closeID != "" || a.tabRename != nil {
		return
	}
	session, ok := a.session(a.Active)
	if !ok || session.Kind != "" {
		return
	}
	bindings := a.shortcuts()
	for _, definition := range domain.ShortcutDefinitions() {
		action := definition.Action
		if action == domain.ShortcutSidebar || action == domain.ShortcutNewTerminal ||
			!session.IsTerminal() && action != domain.ShortcutClosePane {
			continue
		}
		if action == domain.ShortcutTerminalOutput &&
			(a.Settings.TerminalOutputDisabled || a.activePane() != a.Active) {
			continue
		}
		mods, key := shortcutKey(bindings[action])
		if key != ui.KeyUnknown && surface.Shortcut(mods, key) && !c.ShortcutRepeated() {
			a.runTerminalShortcut(action)
		}
	}
}

func (a *App) runTerminalShortcut(action domain.ShortcutAction) {
	if session, ok := a.session(a.Active); !ok || !session.IsTerminal() && action != domain.ShortcutClosePane {
		return
	}
	switch action {
	case domain.ShortcutMonitor:
		a.ToggleMonitor()
	case domain.ShortcutFileManager:
		a.toggleFileManager(a.Active)
	case domain.ShortcutTerminalOutput:
		a.toggleTerminalOutput(a.Active)
	case domain.ShortcutClosePane:
		a.closePane(a.activePane())
	default:
		direction := map[domain.ShortcutAction]domain.PaneDirection{
			domain.ShortcutSplitLeft: domain.PaneLeft, domain.ShortcutFocusLeft: domain.PaneLeft,
			domain.ShortcutSplitRight: domain.PaneRight, domain.ShortcutFocusRight: domain.PaneRight,
			domain.ShortcutSplitUp: domain.PaneUp, domain.ShortcutFocusUp: domain.PaneUp,
			domain.ShortcutSplitDown: domain.PaneDown, domain.ShortcutFocusDown: domain.PaneDown,
			domain.ShortcutSwapLeft: domain.PaneLeft, domain.ShortcutSwapRight: domain.PaneRight,
			domain.ShortcutSwapUp: domain.PaneUp, domain.ShortcutSwapDown: domain.PaneDown,
		}[action]
		switch action {
		case domain.ShortcutSplitLeft, domain.ShortcutSplitRight, domain.ShortcutSplitUp, domain.ShortcutSplitDown:
			a.SplitSessionToward(a.activePane(), direction)
		case domain.ShortcutFocusLeft, domain.ShortcutFocusRight, domain.ShortcutFocusUp, domain.ShortcutFocusDown:
			a.focusPane(direction)
		case domain.ShortcutSwapLeft, domain.ShortcutSwapRight, domain.ShortcutSwapUp, domain.ShortcutSwapDown:
			a.swapPane(a.activePane(), direction)
		}
	}
}

func (a *App) swapPane(id string, direction domain.PaneDirection) {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	rootID := a.workspaceRoot(id)
	root := a.splitTrees[rootID]
	next := domain.AdjacentPane(a.positionedPanes(root), id, direction)
	if next == "" {
		return
	}
	before := measurePane(root, a.paneMinimum).minimum
	if !domain.SwapPanes(root, id, next) {
		return
	}
	if a.paneViewport.scale > 0 {
		available := a.paneViewport.size
		// A restored or resized layout may already be compressed. Allow a
		// swap if it does not make the shortage worse along either axis.
		limit := paneSize{max(available.width, before.width), max(available.height, before.height)}
		if !limit.fits(measurePane(root, a.paneMinimum).minimum) {
			domain.SwapPanes(root, id, next)
			a.rejectPane(rootID, "", "Not enough space to swap these panes.")
			return
		}
	}
	if a.persist() != nil {
		domain.SwapPanes(root, id, next)
		a.setNotice(notificationError, i18n.M("Could not save pane layout. Please try again."))
		return
	}
	a.paneLimit = nil
	a.requestPaneFocus(id)
	a.reconcileMonitor()
	a.refresh()
}

func (a *App) focusPane(direction domain.PaneDirection) {
	id := a.activePane()
	root := a.positionedPanes(a.splitTrees[a.workspaceRoot(id)])
	if next := domain.AdjacentPane(root, id, direction); next != "" {
		a.requestPaneFocus(next)
	}
}

// The request survives layout changes and binds only to the intended pane.
func (a *App) terminalFocus(view ui.Element, id string, autoFocus bool) {
	if a.pendingTerminalFocus == id {
		view.Focus()
		a.pendingTerminalFocus = ""
		a.focusedTerminal, a.Active, a.activeTool = id, id, ""
	} else if autoFocus && a.activeTool == "" && a.pendingToolFocus == "" {
		view.AutoFocus()
	}
	if a.pendingTerminalFocus == "" && a.pendingToolFocus == "" && view.FocusWithin() {
		a.focusedTerminal, a.Active = id, id
		a.activeTool = ""
	}
}

func (a *App) toolPaneFocus(view ui.Element, id string) {
	if a.pendingToolFocus == id {
		view.Focus()
		a.pendingToolFocus = ""
	}
}

func (a *App) trackToolFocus(view ui.Element, id string) {
	if a.pendingTerminalFocus == "" && a.pendingToolFocus == "" && view.FocusWithin() {
		a.activeTool = id
		a.Active = a.paneOwner(id)
	}
}

func (a *App) shortcutConflict(action domain.ShortcutAction, binding domain.Shortcut) i18n.Message {
	if !domain.KnownShortcutAction(action) {
		return i18n.M("Unknown shortcut action.")
	}
	normalized, valid := domain.NormalizeShortcut(binding)
	if !valid {
		return i18n.M("Use Ctrl, Alt, Command or Super with a key, or use F1–F12.")
	}
	if normalized.Key == "" {
		return i18n.Message{}
	}
	if label := domain.ReservedShortcutLabel(normalized, a.windowPlatform); label != "" {
		return i18n.M("%s is reserved for %s.", a.shortcutText(normalized), a.T(label))
	}
	var labels []string
	for _, conflict := range domain.ConflictingShortcuts(a.Settings.Shortcuts, a.windowPlatform, action, normalized) {
		labels = append(labels, a.T(conflict.Label))
	}
	if len(labels) != 0 {
		return i18n.M("This shortcut is already assigned to %s.", strings.Join(labels, " / "))
	}
	return i18n.Message{}
}

func (a *App) shortcutHint(element ui.Element, label string, action domain.ShortcutAction) {
	binding := a.shortcuts()[action]
	mods, key := shortcutKey(binding)
	if key != ui.KeyUnknown {
		element.KeyShortcuts(mods, key).Tooltip(label + " (" + a.shortcutText(binding) + ")")
	}
}

func (a *App) splitMenu(m *ui.Menu, id string) {
	bindings := a.shortcuts()
	for _, split := range []struct {
		action    domain.ShortcutAction
		direction domain.PaneDirection
	}{
		{domain.ShortcutSplitLeft, domain.PaneLeft},
		{domain.ShortcutSplitRight, domain.PaneRight},
		{domain.ShortcutSplitUp, domain.PaneUp},
		{domain.ShortcutSplitDown, domain.PaneDown},
	} {
		item := m.Item(a.T(shortcutLabel(split.action))).ID(string(split.action))
		if mods, key := shortcutKey(bindings[split.action]); key != ui.KeyUnknown {
			item.Shortcut(mods, key)
		}
		if item.Chosen() {
			a.SplitSessionToward(id, split.direction)
		}
	}
	if root := a.splitTrees[a.workspaceRoot(id)]; root != nil {
		positioned := a.positionedPanes(root)
		m.Separator()
		for _, swap := range []struct {
			action    domain.ShortcutAction
			direction domain.PaneDirection
		}{
			{domain.ShortcutSwapLeft, domain.PaneLeft},
			{domain.ShortcutSwapRight, domain.PaneRight},
			{domain.ShortcutSwapUp, domain.PaneUp},
			{domain.ShortcutSwapDown, domain.PaneDown},
		} {
			item := m.Item(a.T(shortcutLabel(swap.action))).ID(string(swap.action)).
				Disabled(domain.AdjacentPane(positioned, id, swap.direction) == "")
			if mods, key := shortcutKey(bindings[swap.action]); key != ui.KeyUnknown {
				item.Shortcut(mods, key)
			}
			if item.Chosen() {
				a.swapPane(id, swap.direction)
			}
		}
	}
}

func (a *App) setShortcut(action domain.ShortcutAction, binding domain.Shortcut, reset bool) bool {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	a.shortcutErrorAction = action
	if reset {
		binding = domain.DefaultShortcuts(a.windowPlatform)[action]
	}
	if conflict := a.shortcutConflict(action, binding); !conflict.Empty() {
		a.shortcutError = conflict
		return false
	}
	old := a.Settings.Shortcuts
	next := domain.NormalizeShortcutOverrides(old)
	if next == nil {
		next = make(map[domain.ShortcutAction]domain.Shortcut)
	}
	if reset {
		delete(next, action)
	} else {
		next[action], _ = domain.NormalizeShortcut(binding)
	}
	a.Settings.Shortcuts = next
	if a.persist() != nil {
		a.Settings.Shortcuts = old
		a.shortcutError = i18n.M("Could not save shortcuts. Please try again.")
		return false
	}
	a.shortcutError = i18n.Message{}
	a.refresh()
	return true
}

func (a *App) resetShortcuts() {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	a.shortcutErrorAction = ""
	old := a.Settings.Shortcuts
	a.Settings.Shortcuts = nil
	if a.persist() != nil {
		a.Settings.Shortcuts = old
		a.shortcutError = i18n.M("Could not save shortcuts. Please try again.")
		return
	}
	a.shortcutError = i18n.Message{}
	a.refresh()
}
