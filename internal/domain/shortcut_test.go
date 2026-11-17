package domain

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestShortcutDefaultsAndValidation(t *testing.T) {
	for _, platform := range []string{"linux", "windows", "darwin"} {
		defaults := DefaultShortcuts(platform)
		if !reflect.DeepEqual(defaults, EffectiveShortcuts(nil, platform)) {
			t.Fatal("a platform default conflicts with a native menu")
		}
		seen := make(map[Shortcut]bool)
		for _, definition := range ShortcutDefinitions() {
			binding := defaults[definition.Action]
			normalized, valid := NormalizeShortcut(binding)
			if !valid || normalized != binding || binding.Key == "" || seen[binding] {
				t.Fatalf("%s %s has an invalid or duplicate default: %+v", platform, definition.Action, binding)
			}
			seen[binding] = true
			if binding.Super != (platform == "darwin") || binding.Ctrl != (platform != "darwin") {
				t.Fatal("default does not follow the platform modifier")
			}
		}
	}
	for _, binding := range []Shortcut{
		{Key: "A"}, {Key: "A", Shift: true}, {Key: "Escape", Ctrl: true},
		{Key: "F13"}, {Key: "Ctrl+A"}, {Key: "Unknown", Super: true},
	} {
		if _, valid := NormalizeShortcut(binding); valid {
			t.Fatalf("invalid binding accepted: %+v", binding)
		}
	}
	for _, binding := range []Shortcut{
		{Key: " a ", Ctrl: true}, {Key: "left", Super: true}, {Key: "enter", Alt: true},
		{Key: "f12"}, {Key: "1", Ctrl: true}, {Key: "Backquote", Super: true},
	} {
		if normalized, valid := NormalizeShortcut(binding); !valid || normalized.Key == "" {
			t.Fatalf("valid binding rejected: %+v", binding)
		}
	}
}

func TestClosePaneShortcutDefaultsAndExistingOverrides(t *testing.T) {
	for _, platform := range []string{"linux", "windows", "darwin"} {
		want := Shortcut{Key: "W", Shift: true, Ctrl: platform != "darwin", Super: platform == "darwin"}
		if got := DefaultShortcuts(platform)[ShortcutClosePane]; got != want {
			t.Fatalf("%s: close shortcut = %+v, want %+v", platform, got, want)
		}
		// A pre-existing user binding keeps priority when a new default is added.
		overrides := map[ShortcutAction]Shortcut{ShortcutMonitor: want}
		effective := EffectiveShortcuts(overrides, platform)
		if effective[ShortcutMonitor] != want || effective[ShortcutClosePane].Key != "" {
			t.Fatal("new close default took over an existing user binding")
		}
		conflicts := ConflictingShortcuts(overrides, platform, ShortcutMonitor, want)
		if len(conflicts) != 1 || conflicts[0].Action != ShortcutClosePane {
			t.Fatal("the inactive close default is missing from conflict detection")
		}
	}
}

func TestShortcutOverridesPreserveDisabledAndFutureActions(t *testing.T) {
	settings := NormalizeSettings(Settings{Shortcuts: map[ShortcutAction]Shortcut{
		ShortcutMonitor:     {Key: "p", Ctrl: true, Alt: true},
		ShortcutFileManager: {},
		ShortcutSplitLeft:   {Key: "bad", Ctrl: true},
		"future-action":     {Key: "F8"},
	}})
	data, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	var restored Settings
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	restored = NormalizeSettings(restored)
	if !reflect.DeepEqual(restored.Shortcuts, settings.Shortcuts) {
		t.Fatal("binding round trip changed custom or disabled actions")
	}
	if _, exists := restored.Shortcuts[ShortcutFileManager]; !exists {
		t.Fatal("disabled shortcut was replaced by its default")
	}
	if _, exists := restored.Shortcuts[ShortcutSplitLeft]; exists {
		t.Fatal("malformed binding did not fall back to its default")
	}
	settings.Shortcuts[ShortcutMonitor] = Shortcut{}
	if restored.Shortcuts[ShortcutMonitor].Key != "P" {
		t.Fatal("normalization shared mutable settings maps")
	}
}

func TestEffectiveShortcutsResolveCorruptedConflicts(t *testing.T) {
	overrides := map[ShortcutAction]Shortcut{
		ShortcutMonitor: {Key: "E", Ctrl: true, Shift: true},
		ShortcutSplitUp: {Key: "E", Ctrl: true, Shift: true},
	}
	effective := EffectiveShortcuts(overrides, "linux")
	if effective[ShortcutMonitor].Key != "E" || effective[ShortcutFileManager].Key != "" ||
		effective[ShortcutSplitUp].Key != "" {
		t.Fatal("duplicate keys have ambiguous dispatch")
	}
	if overrides[ShortcutSplitUp].Key != "E" || len(overrides) != 2 {
		t.Fatal("resolving bindings mutated persisted overrides")
	}
}

func TestNativeMenuShortcutsCannotBecomeUnreachableBindings(t *testing.T) {
	for _, tc := range []struct {
		platform string
		binding  Shortcut
		reserved bool
	}{
		{"darwin", Shortcut{Key: "C", Super: true}, true},
		{"darwin", Shortcut{Key: "Q", Super: true}, true},
		{"darwin", Shortcut{Key: "N", Super: true}, false},
		{"linux", Shortcut{Key: "C", Ctrl: true}, false},
		{"windows", Shortcut{Key: "F4", Alt: true}, true},
	} {
		if ReservedShortcut(tc.binding, tc.platform) != tc.reserved {
			t.Fatalf("wrong reservation on %s: %+v", tc.platform, tc.binding)
		}
		bindings := EffectiveShortcuts(map[ShortcutAction]Shortcut{ShortcutMonitor: tc.binding}, tc.platform)
		if tc.reserved && bindings[ShortcutMonitor].Key != "" {
			t.Fatal("an unreachable imported binding was enabled")
		}
	}
}

func TestShortcutConflictsIncludeInactiveAndDefaultBindings(t *testing.T) {
	binding := Shortcut{Key: "E", Ctrl: true, Shift: true}
	overrides := map[ShortcutAction]Shortcut{
		ShortcutMonitor:   binding,
		ShortcutSplitLeft: binding,
		ShortcutSidebar:   {},
		"future-action":   binding,
	}
	configured := ConfiguredShortcuts(overrides, "linux")
	effective := EffectiveShortcuts(overrides, "linux")
	if configured[ShortcutFileManager] != binding || effective[ShortcutFileManager].Key != "" ||
		configured[ShortcutSplitLeft] != binding || effective[ShortcutSplitLeft].Key != "" {
		t.Fatal("configured bindings lost the default or inactive duplicate")
	}
	got := ConflictingShortcuts(overrides, "linux", ShortcutMonitor, Shortcut{Key: " e ", Ctrl: true, Shift: true})
	want := []ShortcutDefinition{
		{ShortcutFileManager, "Toggle file manager"},
		{ShortcutSplitLeft, "Split left"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("conflicts = %+v, want %+v", got, want)
	}
	for _, binding := range []Shortcut{{}, {Key: "F8"}, {Key: "invalid"}} {
		if got := ConflictingShortcuts(overrides, "linux", ShortcutMonitor, binding); len(got) != 0 {
			t.Fatalf("empty, unused or invalid binding has conflicts: %+v", got)
		}
	}
	configured[ShortcutMonitor] = Shortcut{Key: "F7"}
	if overrides[ShortcutMonitor] != binding || len(overrides) != 4 {
		t.Fatal("conflict inspection changed persisted settings")
	}
	if got := ConflictingShortcuts(nil, "linux", ShortcutMonitor, DefaultShortcuts("linux")[ShortcutMonitor]); len(got) != 0 {
		t.Fatal("an action conflicts with its own binding")
	}
}

func TestReservedShortcutConflictNames(t *testing.T) {
	for _, tc := range []struct {
		platform string
		binding  Shortcut
		want     string
	}{
		{"windows", Shortcut{Key: "F4", Alt: true}, "Close window"},
		{"linux", Shortcut{Key: "F4", Alt: true}, "Close window"},
		{"darwin", Shortcut{Key: " c ", Super: true}, "Copy"},
		{"darwin", Shortcut{Key: "X", Super: true}, "Cut"},
		{"darwin", Shortcut{Key: "A", Super: true}, "Select all"},
		{"darwin", Shortcut{Key: "Q", Super: true}, "Quit"},
		{"darwin", Shortcut{Key: "V", Super: true}, "Paste"},
		{"darwin", Shortcut{Key: "V", Super: true, Alt: true, Shift: true}, "Paste and match style"},
		{"darwin", Shortcut{Key: "Z", Super: true}, "Undo"},
		{"darwin", Shortcut{Key: "Z", Super: true, Shift: true}, "Redo"},
		{"darwin", Shortcut{Key: "W", Super: true}, "Close window"},
		{"darwin", Shortcut{Key: "H", Super: true}, "Hide application"},
		{"darwin", Shortcut{Key: "H", Super: true, Alt: true}, "Hide other applications"},
		{"darwin", Shortcut{Key: "M", Super: true}, "Minimize window"},
		{"darwin", Shortcut{Key: "Tab", Super: true}, "Switch applications"},
		{"darwin", Shortcut{Key: "Tab", Super: true, Shift: true}, "Switch applications"},
		{"darwin", Shortcut{Key: "C", Super: true, Shift: true}, ""},
		{"linux", Shortcut{Key: "C", Ctrl: true}, ""},
		{"windows", Shortcut{Key: "F4", Ctrl: true, Alt: true}, ""},
		{"darwin", Shortcut{}, ""},
	} {
		if got := ReservedShortcutLabel(tc.binding, tc.platform); got != tc.want {
			t.Errorf("%s %+v: reserved label = %q, want %q", tc.platform, tc.binding, got, tc.want)
		}
	}
}
