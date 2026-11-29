package domain

import (
	"strconv"
	"strings"
)

type ShortcutAction string

const (
	ShortcutSidebar        ShortcutAction = "toggle-sidebar"
	ShortcutMonitor        ShortcutAction = "toggle-monitor"
	ShortcutFileManager    ShortcutAction = "toggle-file-manager"
	ShortcutTerminalOutput ShortcutAction = "toggle-terminal-output"
	ShortcutNewTerminal    ShortcutAction = "new-terminal"
	ShortcutClosePane      ShortcutAction = "close-pane"
	ShortcutSplitLeft      ShortcutAction = "split-left"
	ShortcutSplitRight     ShortcutAction = "split-right"
	ShortcutSplitUp        ShortcutAction = "split-up"
	ShortcutSplitDown      ShortcutAction = "split-down"
	ShortcutFocusLeft      ShortcutAction = "focus-left"
	ShortcutFocusRight     ShortcutAction = "focus-right"
	ShortcutFocusUp        ShortcutAction = "focus-up"
	ShortcutFocusDown      ShortcutAction = "focus-down"
	ShortcutSwapLeft       ShortcutAction = "swap-left"
	ShortcutSwapRight      ShortcutAction = "swap-right"
	ShortcutSwapUp         ShortcutAction = "swap-up"
	ShortcutSwapDown       ShortcutAction = "swap-down"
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
		{ShortcutTerminalOutput, "Toggle formatted terminal output"},
		{ShortcutNewTerminal, "New local terminal"},
		{ShortcutClosePane, "Close current pane"},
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
		case ShortcutTerminalOutput:
			binding.Key = "O"
		case ShortcutNewTerminal:
			binding.Key, binding.Shift = "N", false
		case ShortcutClosePane:
			binding.Key = "W"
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

// ReservedShortcutLabel identifies commands taken by the app's native menus or
// window system before MyGo's terminal shortcuts can receive them. Labels are
// source messages; the app translates them when displaying a conflict.
func ReservedShortcutLabel(binding Shortcut, platform string) string {
	binding, valid := NormalizeShortcut(binding)
	if !valid || binding.Key == "" {
		return ""
	}
	if binding.Alt && !binding.Ctrl && !binding.Super && binding.Key == "F4" {
		return "Close window"
	}
	if platform == "darwin" && binding.Super && !binding.Ctrl {
		switch binding.Key {
		case "C", "X", "A", "Q":
			if !binding.Shift && !binding.Alt {
				return map[string]string{"C": "Copy", "X": "Cut", "A": "Select all", "Q": "Quit"}[binding.Key]
			}
		case "V":
			if binding.Shift == binding.Alt {
				if binding.Shift {
					return "Paste and match style"
				}
				return "Paste"
			}
		case "Z":
			if !binding.Alt {
				if binding.Shift {
					return "Redo"
				}
				return "Undo"
			}
		case "W":
			if !binding.Shift {
				return "Close window"
			}
		case "H":
			if !binding.Shift {
				if binding.Alt {
					return "Hide other applications"
				}
				return "Hide application"
			}
		case "M":
			if !binding.Shift {
				return "Minimize window"
			}
		case "Tab":
			return "Switch applications"
		}
	}
	return ""
}

func ReservedShortcut(binding Shortcut, platform string) bool {
	return ReservedShortcutLabel(binding, platform) != ""
}

// ConfiguredShortcuts includes requested bindings even when duplicates or
// reserved keys keep them inactive at dispatch time. Editors must validate this
// configuration, not the filtered effective map, so no hidden assignment can
// unexpectedly reactivate after another action is changed.
func ConfiguredShortcuts(overrides map[ShortcutAction]Shortcut, platform string) map[ShortcutAction]Shortcut {
	result := DefaultShortcuts(platform)
	for action, binding := range NormalizeShortcutOverrides(overrides) {
		if KnownShortcutAction(action) {
			result[action] = binding
		}
	}
	return result
}

// ConflictingShortcuts returns all other actions requesting the same binding,
// in definition order. An action's own binding and disabled actions are ignored.
func ConflictingShortcuts(overrides map[ShortcutAction]Shortcut, platform string, action ShortcutAction, binding Shortcut) []ShortcutDefinition {
	binding, valid := NormalizeShortcut(binding)
	if !valid || binding.Key == "" {
		return nil
	}
	configured := ConfiguredShortcuts(overrides, platform)
	var conflicts []ShortcutDefinition
	for _, definition := range ShortcutDefinitions() {
		if definition.Action != action && configured[definition.Action] == binding {
			conflicts = append(conflicts, definition)
		}
	}
	return conflicts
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
