package domain

import (
	"strconv"
	"strings"
)

type ShortcutAction string

const (
	ShortcutSidebar     ShortcutAction = "toggle-sidebar"
	ShortcutMonitor     ShortcutAction = "toggle-monitor"
	ShortcutFileManager ShortcutAction = "toggle-file-manager"
	ShortcutNewTerminal ShortcutAction = "new-terminal"
	ShortcutSplitLeft   ShortcutAction = "split-left"
	ShortcutSplitRight  ShortcutAction = "split-right"
	ShortcutSplitUp     ShortcutAction = "split-up"
	ShortcutSplitDown   ShortcutAction = "split-down"
	ShortcutFocusLeft   ShortcutAction = "focus-left"
	ShortcutFocusRight  ShortcutAction = "focus-right"
	ShortcutFocusUp     ShortcutAction = "focus-up"
	ShortcutFocusDown   ShortcutAction = "focus-down"
	ShortcutSwapLeft    ShortcutAction = "swap-left"
	ShortcutSwapRight   ShortcutAction = "swap-right"
	ShortcutSwapUp      ShortcutAction = "swap-up"
	ShortcutSwapDown    ShortcutAction = "swap-down"
)

// Shortcut uses stable key names rather than a UI toolkit's numeric key codes.
// An explicit empty binding disables an action; an absent override uses defaults.
type Shortcut struct {
	Key   string `json:"key,omitempty"`
	Ctrl  bool   `json:"ctrl,omitempty"`
	Alt   bool   `json:"alt,omitempty"`
	Shift bool   `json:"shift,omitempty"`
	Super bool   `json:"super,omitempty"`
}

type ShortcutDefinition struct {
	Action ShortcutAction
	Label  string
}

func ShortcutDefinitions() []ShortcutDefinition {
	return []ShortcutDefinition{
		{ShortcutMonitor, "Toggle system monitor"},
		{ShortcutFileManager, "Toggle file manager"},
		{ShortcutNewTerminal, "New local terminal"},
		{ShortcutSplitLeft, "Split left"},
		{ShortcutSplitRight, "Split right"},
		{ShortcutSplitUp, "Split up"},
		{ShortcutSplitDown, "Split down"},
		{ShortcutFocusLeft, "Focus pane left"},
		{ShortcutFocusRight, "Focus pane right"},
		{ShortcutFocusUp, "Focus pane up"},
		{ShortcutFocusDown, "Focus pane down"},
		{ShortcutSwapLeft, "Swap pane left"},
		{ShortcutSwapRight, "Swap pane right"},
		{ShortcutSwapUp, "Swap pane up"},
		{ShortcutSwapDown, "Swap pane down"},
		{ShortcutSidebar, "Toggle sidebar"},
	}
}

func KnownShortcutAction(action ShortcutAction) bool {
	for _, definition := range ShortcutDefinitions() {
		if definition.Action == action {
			return true
		}
	}
	return false
}

func DefaultShortcuts(platform string) map[ShortcutAction]Shortcut {
	result := make(map[ShortcutAction]Shortcut)
	for _, definition := range ShortcutDefinitions() {
		binding := Shortcut{Ctrl: platform != "darwin", Super: platform == "darwin", Shift: true}
		switch definition.Action {
		case ShortcutMonitor:
			binding.Key = "M"
		case ShortcutFileManager:
			binding.Key = "E"
		case ShortcutNewTerminal:
			binding.Key, binding.Shift = "N", false
		case ShortcutSidebar:
			binding.Key = "B"
		case ShortcutSplitLeft, ShortcutFocusLeft, ShortcutSwapLeft:
			binding.Key = "Left"
		case ShortcutSplitRight, ShortcutFocusRight, ShortcutSwapRight:
			binding.Key = "Right"
		case ShortcutSplitUp, ShortcutFocusUp, ShortcutSwapUp:
			binding.Key = "Up"
		case ShortcutSplitDown, ShortcutFocusDown, ShortcutSwapDown:
			binding.Key = "Down"
		}
		switch definition.Action {
		case ShortcutFocusLeft, ShortcutFocusRight, ShortcutFocusUp, ShortcutFocusDown:
			binding.Shift, binding.Alt = false, true
		case ShortcutSwapLeft, ShortcutSwapRight, ShortcutSwapUp, ShortcutSwapDown:
			binding.Alt = true
		}
		result[definition.Action] = binding
	}
	return result
}

func NormalizeShortcut(binding Shortcut) (Shortcut, bool) {
	key := strings.TrimSpace(binding.Key)
	if key == "" {
		return Shortcut{}, true
	}
	if len(key) == 1 && strings.Contains("ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789", strings.ToUpper(key)) {
		binding.Key = strings.ToUpper(key)
		return binding, binding.Ctrl || binding.Alt || binding.Super
	}
	for _, name := range []string{
		"Enter", "Tab", "Space", "Backspace", "Delete", "Insert",
		"Home", "End", "PageUp", "PageDown", "Left", "Right", "Up", "Down",
		"Minus", "Equal", "Comma", "Period", "Slash", "Semicolon", "Quote",
		"BracketLeft", "BracketRight", "Backslash", "Backquote",
	} {
		if strings.EqualFold(key, name) {
			binding.Key = name
			return binding, binding.Ctrl || binding.Alt || binding.Super
		}
	}
	if strings.HasPrefix(strings.ToUpper(key), "F") {
		n, err := strconv.Atoi(key[1:])
		if err == nil && n >= 1 && n <= 12 {
			binding.Key = "F" + strconv.Itoa(n)
			return binding, true
		}
	}
	return Shortcut{}, false
}

// NormalizeShortcutOverrides copies the map so settings snapshots never share
// mutable bindings. Unknown actions are retained for forward compatibility.
func NormalizeShortcutOverrides(overrides map[ShortcutAction]Shortcut) map[ShortcutAction]Shortcut {
	if len(overrides) == 0 {
		return nil
	}
	result := make(map[ShortcutAction]Shortcut, len(overrides))
	for action, binding := range overrides {
		if normalized, valid := NormalizeShortcut(binding); valid {
			result[action] = normalized
		}
	}
	return result
}

// ReservedShortcut covers commands taken by the app's native menus or window
// system before MyGo's terminal shortcuts can receive them.
func ReservedShortcut(binding Shortcut, platform string) bool {
	if binding.Alt && !binding.Ctrl && !binding.Super && binding.Key == "F4" {
		return true
	}
	if platform == "darwin" && binding.Super && !binding.Ctrl {
		switch binding.Key {
		case "C", "X", "A", "Q":
			return !binding.Shift && !binding.Alt
		case "V":
			return binding.Shift == binding.Alt
		case "Z":
			return !binding.Alt
		case "W", "H", "M":
			return !binding.Shift
		case "Tab":
			return true
		}
	}
	return false
}

// EffectiveShortcuts gives explicit overrides priority over defaults. Damaged
// or hand-edited duplicate bindings never invoke more than one action.
func EffectiveShortcuts(overrides map[ShortcutAction]Shortcut, platform string) map[ShortcutAction]Shortcut {
	result := DefaultShortcuts(platform)
	used := make(map[Shortcut]bool)
	overrides = NormalizeShortcutOverrides(overrides)
	for _, explicit := range []bool{true, false} {
		for _, definition := range ShortcutDefinitions() {
			binding, present := overrides[definition.Action]
			if present != explicit {
				continue
			}
			if !present {
				binding = result[definition.Action]
			}
			if binding.Key != "" && (used[binding] || ReservedShortcut(binding, platform)) {
				binding = Shortcut{}
			}
			result[definition.Action] = binding
			if binding.Key != "" {
				used[binding] = true
			}
		}
	}
	return result
}
