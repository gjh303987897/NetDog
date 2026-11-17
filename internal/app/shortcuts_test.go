package app

import (
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	"netcatty/internal/store"
)

func pressShortcut(tt *ui.Tester, binding domain.Shortcut) {
	mods, key := shortcutKey(binding)
	tt.Key(mods, key)
}

func waitShortcutInput(t *testing.T, conn *fileManagerTestConn, expected string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	var sent string
	for time.Now().Before(deadline) {
		conn.mu.Lock()
		sent = conn.sent
		conn.mu.Unlock()
		if sent == expected {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("terminal input = %q, want %q", sent, expected)
}

func TestShortcutEditorRecordConflictCancelAndPersistence(t *testing.T) {
	a := New()
	a.WindowOptions("linux")
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1000, 760)
	for _, label := range []string{"Settings", "Keyboard shortcuts", "Edit shortcut for Toggle system monitor"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyB)
	if a.Settings.SidebarHidden || !tt.HasText("This shortcut is already assigned to Toggle sidebar.") {
		t.Fatal("recording invoked a shortcut or failed to show its conflict")
	}
	if save, ok := tt.Access("Save shortcut"); !ok || !save.Disabled {
		t.Fatal("a conflicting shortcut can be saved")
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyP)
	if err := tt.Click("Save shortcut"); err != nil {
		t.Fatal(err)
	}
	custom := domain.Shortcut{Key: "P", Ctrl: true, Alt: true}
	if a.shortcutEdit.Open || a.shortcuts()[domain.ShortcutMonitor] != custom {
		t.Fatal("recorded binding was not applied")
	}
	restarted := New()
	if err := restarted.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	if restarted.shortcuts()[domain.ShortcutMonitor] != custom {
		t.Fatal("relaunch lost the binding")
	}
	if err := tt.Click("Edit shortcut for Toggle system monitor"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyA)
	if !tt.HasText("Use Ctrl, Alt, Command or Super with a key, or use F1–F12.") {
		t.Fatal("plain typing was accepted as a shortcut")
	}
	tt.Key(0, ui.KeyEscape)
	if a.shortcutEdit.Open || a.shortcuts()[domain.ShortcutMonitor] != custom || !a.shortcutError.Empty() {
		t.Fatal("Escape changed the saved binding")
	}
	if err := tt.Click("Edit shortcut for Toggle system monitor"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyBackspace)
	if err := tt.Click("Save shortcut"); err != nil {
		t.Fatal(err)
	}
	if binding, exists := a.Settings.Shortcuts[domain.ShortcutMonitor]; !exists || binding.Key != "" {
		t.Fatal("clearing the recorder did not persist a disabled shortcut")
	}
	if err := tt.Click("Reset shortcut for Toggle system monitor"); err != nil {
		t.Fatal(err)
	}
	if _, exists := a.Settings.Shortcuts[domain.ShortcutMonitor]; exists {
		t.Fatal("reset did not return the action to its platform default")
	}
	if err := tt.Click("Disable shortcut for Toggle file manager"); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if value, present := loaded.Settings.Shortcuts[domain.ShortcutFileManager]; !present || value.Key != "" {
		t.Fatal("disabled binding was not saved")
	}
	tt.Scroll(950, 650, 0, 10000)
	if err := tt.Click("Restore all default shortcuts"); err != nil {
		t.Fatal(err)
	}
	if len(a.Settings.Shortcuts) != 0 {
		t.Fatal("restore all left custom bindings behind")
	}
	tt.Scroll(950, 200, 0, -10000)
	if err := tt.Click("Back to settings"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Application behavior is stored in the native vault file.") {
		t.Fatal("cannot return to the original settings page")
	}
}

func TestShortcutResetConflictAndSaveFailure(t *testing.T) {
	a := New()
	a.WindowOptions("linux")
	if !a.setShortcut(domain.ShortcutMonitor, domain.Shortcut{Key: "P", Alt: true}, false) ||
		!a.setShortcut(domain.ShortcutFileManager, domain.Shortcut{Key: "M", Ctrl: true, Shift: true}, false) {
		t.Fatal("nonconflicting bindings were rejected")
	}
	if a.setShortcut(domain.ShortcutMonitor, domain.Shortcut{}, true) || a.shortcutError.Empty() ||
		a.shortcuts()[domain.ShortcutMonitor].Key != "P" {
		t.Fatal("reset silently stole another action's binding")
	}
	a.resetShortcuts()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.store = s
	// Force an atomic-save failure without relying on platform permission bits.
	if err := os.Mkdir(s.Path()+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	if a.setShortcut(domain.ShortcutMonitor, domain.Shortcut{Key: "F8"}, false) ||
		len(a.Settings.Shortcuts) != 0 || a.SaveError() == nil {
		t.Fatal("failed save changed active bindings or hid its error")
	}
}

func TestShortcutConflictNamesEveryConfigurableAction(t *testing.T) {
	for _, platform := range []string{"linux", "windows", "darwin"} {
		for _, language := range []string{domain.LanguageEnglish, domain.LanguageChinese} {
			a := New()
			a.WindowOptions(platform)
			a.Settings.Language = language
			for _, definition := range domain.ShortcutDefinitions() {
				for _, custom := range []bool{false, true} {
					a.Settings.Shortcuts = nil
					binding := a.shortcuts()[definition.Action]
					if custom {
						binding = domain.Shortcut{Key: "F8"}
						if !a.setShortcut(definition.Action, binding, false) {
							t.Fatal("custom binding was rejected")
						}
					}
					edited := domain.ShortcutMonitor
					if definition.Action == edited {
						edited = domain.ShortcutFileManager
					}
					want := a.T("This shortcut is already assigned to %s.", a.T(definition.Label))
					if got := a.shortcutConflict(edited, binding).Text(a.Locale()); got != want {
						t.Fatalf("%s %s %s custom=%v: conflict = %q, want %q",
							platform, language, definition.Action, custom, got, want)
					}
					if a.setShortcut(edited, binding, false) {
						t.Fatal("a duplicate binding was saved")
					}
					if !a.shortcutConflict(definition.Action, binding).Empty() {
						t.Fatal("an action conflicts with itself")
					}
				}
			}
		}
	}
}

func TestShortcutReservedConflictShowsOperationAndClears(t *testing.T) {
	for _, tc := range []struct {
		platform string
		language string
		binding  domain.Shortcut
		label    string
	}{
		{"linux", domain.LanguageEnglish, domain.Shortcut{Key: "F4", Alt: true}, "Close window"},
		{"windows", domain.LanguageChinese, domain.Shortcut{Key: "F4", Alt: true}, "Close window"},
		{"darwin", domain.LanguageEnglish, domain.Shortcut{Key: "C", Super: true}, "Copy"},
		{"darwin", domain.LanguageChinese, domain.Shortcut{Key: "Z", Super: true, Shift: true}, "Redo"},
	} {
		t.Run(tc.platform+"/"+tc.label, func(t *testing.T) {
			a := New()
			a.WindowOptions(tc.platform)
			a.Settings.Language = tc.language
			a.Section, a.settingsShortcuts = SectionSettings, true
			tt := ui.NewTester(a.View, 1000, 760)
			if err := tt.Click(a.T("Edit shortcut for %s", a.T("Toggle system monitor"))); err != nil {
				t.Fatal(err)
			}
			original := a.shortcuts()[domain.ShortcutMonitor]
			if !tt.HasText(a.T("Current shortcut: %s", a.shortcutText(original))) {
				t.Fatal("editor does not identify the current binding")
			}
			pressShortcut(tt, tc.binding)
			message := a.T("%s is reserved for %s.", a.shortcutText(tc.binding), a.T(tc.label))
			if !tt.HasText(message) || !tt.HasText(a.shortcutText(tc.binding)) {
				t.Fatal("reserved conflict does not identify the combination and operation")
			}
			if save, ok := tt.Access(a.T("Save shortcut")); !ok || !save.Disabled {
				t.Fatal("reserved binding can be saved")
			}
			tt.Key(0, ui.KeyEnter)
			if !a.shortcutEdit.Open || a.shortcuts()[domain.ShortcutMonitor] != original {
				t.Fatal("Enter saved a reserved binding")
			}
			tt.Key(0, ui.KeyF7)
			if tt.HasText(message) {
				t.Fatal("conflict remained after recording a free combination")
			}
			if err := tt.Click(a.T("Save shortcut")); err != nil {
				t.Fatal(err)
			}
			if a.shortcutEdit.Open || a.shortcuts()[domain.ShortcutMonitor].Key != "F7" {
				t.Fatal("valid custom binding was not saved")
			}
		})
	}
}

func TestShortcutNativeMenuCommandConflictNames(t *testing.T) {
	a := New()
	a.Section, a.settingsShortcuts = SectionSettings, true
	tt := ui.NewTester(a.View, 1000, 760)
	if err := tt.Click("Edit shortcut for Toggle system monitor"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ command, label string }{
		{"copy", "Copy"}, {"cut", "Cut"}, {"paste", "Paste"},
		{"pasteAndMatchStyle", "Paste and match style"}, {"selectAll", "Select all"},
		{"undo", "Undo"}, {"redo", "Redo"}, {"delete", "Delete"},
	} {
		tt.Key(0, ui.KeyF8)
		if !a.recordShortcut(ui.InputEvent{Kind: ui.InputCommand, Text: tc.command}) {
			t.Fatal("native menu command was not consumed")
		}
		tt.Frame()
		if !tt.HasText(a.T("This key combination is reserved for %s.", a.T(tc.label))) {
			t.Fatalf("%s command has no named conflict", tc.command)
		}
		if save, ok := tt.Access("Save shortcut"); !ok || !save.Disabled {
			t.Fatal("native menu command left the previous recording saveable")
		}
	}
}

func TestShortcutInactiveConflictIsVisibleAndRepairable(t *testing.T) {
	a := New()
	a.WindowOptions("linux")
	a.Section, a.settingsShortcuts = SectionSettings, true
	a.Settings.Shortcuts = map[domain.ShortcutAction]domain.Shortcut{
		domain.ShortcutMonitor:     {Key: "F8"},
		domain.ShortcutFileManager: {Key: "F8"},
	}
	tt := ui.NewTester(a.View, 1000, 760)
	for _, message := range []string{
		"This shortcut is already assigned to Toggle system monitor.",
		"This shortcut is already assigned to Toggle file manager.",
		"This shortcut is inactive until its conflict is resolved.",
	} {
		if !tt.HasText(message) {
			t.Fatalf("loaded conflict is hidden: %s", message)
		}
	}
	if a.shortcuts()[domain.ShortcutFileManager].Key != "" {
		t.Fatal("inactive duplicate is dispatched")
	}
	if err := tt.Click("Edit shortcut for Toggle file manager"); err != nil {
		t.Fatal(err)
	}
	if a.shortcutEdit.Binding.Key != "F8" || !tt.HasText("Current shortcut: F8") {
		t.Fatal("editor lost the inactive binding")
	}
	tt.Key(0, ui.KeyF9)
	if err := tt.Click("Save shortcut"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("This shortcut is inactive until its conflict is resolved.") ||
		a.shortcuts()[domain.ShortcutMonitor].Key != "F8" ||
		a.shortcuts()[domain.ShortcutFileManager].Key != "F9" {
		t.Fatal("editing an inactive binding did not resolve its conflict")
	}
	// A third action must also see conflicts that dispatch filtering hides.
	a.Settings.Shortcuts[domain.ShortcutFileManager] = domain.Shortcut{Key: "F8"}
	got := a.shortcutConflict(domain.ShortcutNewTerminal, domain.Shortcut{Key: "F8"}).Text(a.Locale())
	want := "This shortcut is already assigned to Toggle system monitor / Toggle file manager."
	if got != want {
		t.Fatalf("multiple conflicts = %q, want %q", got, want)
	}
}

func TestShortcutRecorderKeyboardSaveAndTabNavigation(t *testing.T) {
	a := New()
	a.WindowOptions("linux")
	a.Section, a.settingsShortcuts = SectionSettings, true
	tt := ui.NewTester(a.View, 1000, 760)
	if err := tt.Click("Edit shortcut for Toggle system monitor"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyF7)
	tt.Key(0, ui.KeyEnter)
	if a.shortcutEdit.Open || a.shortcuts()[domain.ShortcutMonitor].Key != "F7" {
		t.Fatal("Enter did not save a valid recording")
	}
	if err := tt.Click("Edit shortcut for Toggle system monitor"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyF8)
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("Cancel") {
		t.Fatal("recorder trapped Tab instead of allowing dialog navigation")
	}
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("Save shortcut") {
		t.Fatal("keyboard navigation did not reach Save")
	}
	tt.Key(0, ui.KeyEnter)
	if a.shortcutEdit.Open || a.shortcuts()[domain.ShortcutMonitor].Key != "F8" {
		t.Fatal("keyboard activation did not save")
	}
	if !a.setShortcut(domain.ShortcutFileManager, domain.Shortcut{Key: "M", Ctrl: true, Shift: true}, false) {
		t.Fatal("could not set up a reset conflict")
	}
	tt.Frame()
	if err := tt.Click("Reset shortcut for Toggle system monitor"); err != nil {
		t.Fatal(err)
	}
	message, ok := tt.Find("This shortcut is already assigned to Toggle file manager.")
	if !ok || message.Y < 44 || message.Y+message.H > 734 {
		t.Fatal("reset conflict is not visible next to the edited action")
	}
}

func TestCustomTerminalShortcutsFocusScopeAndKeyRepeat(t *testing.T) {
	for _, platform := range []string{"linux", "windows", "darwin"} {
		t.Run(platform, func(t *testing.T) {
			a, conn := testFileManagerApp(t, t.TempDir())
			a.WindowOptions(platform)
			id, original := a.Active, a.terminals[a.Active]
			if !a.setShortcut(domain.ShortcutMonitor, domain.Shortcut{Key: "F7"}, false) ||
				!a.setShortcut(domain.ShortcutFileManager, domain.Shortcut{Key: "F8"}, false) {
				t.Fatal("custom bindings were rejected")
			}
			tt := ui.NewTester(a.View, 1180, 760)
			tt.Type("before")
			tt.Key(0, ui.KeyF7)
			if !a.monitorOpen || !tt.HasText("System monitor") {
				t.Fatal("custom shortcut did not show the monitor")
			}
			tt.KeyRepeat(0, ui.KeyF7)
			if !a.monitorOpen {
				t.Fatal("held key repeatedly toggled the monitor")
			}
			tt.Key(0, ui.KeyF7)
			if a.monitorOpen {
				t.Fatal("monitor cannot be hidden by the same shortcut")
			}
			tt.Key(0, ui.KeyF8)
			pane := waitManager(t, a, id)
			tt.Frame()
			tt.KeyRepeat(0, ui.KeyF8)
			if a.fileManagers[id] != pane {
				t.Fatal("held file-manager shortcut closed it")
			}
			tt.Key(0, ui.KeyF8)
			if !tt.Focused("Terminal") {
				t.Fatal("closing the file manager did not restore shell focus")
			}
			tt.Type("after")
			waitShortcutInput(t, conn, "beforeafter")
			if a.fileManagers[id] != nil || a.terminals[id] != original {
				t.Fatal("file manager did not return to the original shell")
			}
			if err := tt.Click("Search hosts"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyF7)
			tt.Key(0, ui.KeyF8)
			pressShortcut(tt, a.shortcuts()[domain.ShortcutSplitLeft])
			if a.monitorOpen || a.fileManagers[id] != nil || len(a.Sessions) != 1 {
				t.Fatal("pane shortcuts captured keys in the vault search field")
			}
			if err := tt.Click("Settings"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyF7)
			pressShortcut(tt, a.shortcuts()[domain.ShortcutNewTerminal])
			if a.Section != SectionSettings || a.monitorOpen || len(a.Sessions) != 1 {
				t.Fatal("terminal shortcuts ran on the settings page")
			}
			if err := tt.Click("Local files"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !a.setShortcut(domain.ShortcutMonitor, domain.Shortcut{}, false) {
				t.Fatal("disabling a shortcut failed")
			}
			tt.Frame()
			tt.Key(0, ui.KeyF7)
			if a.monitorOpen {
				t.Fatal("disabled shortcut still runs")
			}
		})
	}
}

func TestDirectionalSplitShortcutsAndRealPaneFocus(t *testing.T) {
	for _, platform := range []string{"linux", "windows", "darwin"} {
		t.Run(platform, func(t *testing.T) {
			a, conn := testFileManagerApp(t, t.TempDir())
			a.WindowOptions(platform)
			original := a.Active
			tt := ui.NewTester(a.View, 1280, 900)
			for index, tc := range []struct {
				split    domain.ShortcutAction
				back     domain.ShortcutAction
				opposite domain.PaneDirection
			}{
				{domain.ShortcutSplitLeft, domain.ShortcutFocusRight, domain.PaneRight},
				{domain.ShortcutSplitRight, domain.ShortcutFocusLeft, domain.PaneLeft},
				{domain.ShortcutSplitUp, domain.ShortcutFocusDown, domain.PaneDown},
				{domain.ShortcutSplitDown, domain.ShortcutFocusUp, domain.PaneUp},
			} {
				before := len(a.Sessions)
				mods, key := shortcutKey(a.shortcuts()[tc.split])
				tt.Key(mods, key)
				if len(a.Sessions) != before+1 || a.Active == original || a.pendingTerminalFocus != "" {
					t.Fatalf("%s did not create and focus its new terminal", tc.split)
				}
				child := a.Active
				if got := domain.AdjacentPane(a.splitTrees[original], child, tc.opposite); got != original {
					t.Fatalf("%s placed the terminal on the wrong side: neighbor %q", tc.split, got)
				}
				tt.KeyRepeat(mods, key)
				if len(a.Sessions) != before+1 {
					t.Fatal("holding split created extra processes")
				}
				pressShortcut(tt, a.shortcuts()[tc.back])
				if a.Active != original || a.pendingTerminalFocus != "" {
					t.Fatalf("directional navigation did not return to the original pane: %s", a.Active)
				}
				tt.Type(string(rune('a' + index)))
			}
			deadline := time.Now().Add(time.Second)
			var sent string
			for time.Now().Before(deadline) {
				conn.mu.Lock()
				sent = conn.sent
				conn.mu.Unlock()
				if sent == "abcd" {
					break
				}
				time.Sleep(time.Millisecond)
			}
			if sent != "abcd" {
				t.Fatalf("pane navigation changed selection without moving input focus: %q", sent)
			}
		})
	}
}

func TestNewTerminalCustomShortcutAndRepeat(t *testing.T) {
	a := New()
	a.WindowOptions("linux")
	t.Cleanup(a.CloseAll)
	if !a.setShortcut(domain.ShortcutNewTerminal, domain.Shortcut{Key: "Enter", Super: true}, false) {
		t.Fatal("could not customize the new terminal shortcut")
	}
	tt := ui.NewTester(a.View, 1000, 680)
	tt.Key(ui.Super, ui.KeyEnter)
	if len(a.Sessions) != 1 || !a.Sessions[0].Local || a.terminals[a.Active] == nil {
		t.Fatal("custom shortcut did not start a terminal from the empty page")
	}
	tt.KeyRepeat(ui.Super, ui.KeyEnter)
	tt.Key(ui.Ctrl, ui.KeyN)
	if len(a.Sessions) != 1 {
		t.Fatal("repeat or the retired default created a terminal")
	}
	tt.Key(ui.Super, ui.KeyEnter)
	if len(a.Sessions) != 2 {
		t.Fatal("custom shortcut cannot open a second terminal")
	}
}

func TestSplitMenuUsesFocusedChildAndSupportsAllDirections(t *testing.T) {
	a := New()
	a.Sessions = []domain.Session{
		{ID: "root", Title: "Root terminal", Local: true, Status: domain.SessionConnected},
		{ID: "child", Title: "Child terminal", RootID: "root", Local: true, Status: domain.SessionConnected},
	}
	a.Active = "child"
	layout := &domain.Pane{SessionID: "root"}
	domain.SplitPane(&layout, "root", "child", domain.SplitVertical)
	a.splitTrees["root"] = layout
	extensionTerminal(t, a, "root")
	extensionTerminal(t, a, "child")
	t.Cleanup(a.CloseAll)
	tt := ui.NewTester(a.View, 1280, 900)
	if err := tt.RightClick("Root terminal"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Split left"); err != nil {
		t.Fatal(err)
	}
	if got := domain.PaneSessions(a.splitTrees["root"]); !reflect.DeepEqual(got, []string{"root", a.Active, "child"}) {
		t.Fatalf("tab menu split the wrong pane: %v", got)
	}
}

func TestShortcutsStayLocalDuringSync(t *testing.T) {
	a := New()
	local := map[domain.ShortcutAction]domain.Shortcut{domain.ShortcutMonitor: {Key: "F7"}}
	a.Settings.Shortcuts = local
	state := a.portableState()
	if len(state.Settings.Shortcuts) != 0 {
		t.Fatal("device-specific keys were uploaded")
	}
	state.Settings.Shortcuts = map[domain.ShortcutAction]domain.Shortcut{domain.ShortcutMonitor: {Key: "F8"}}
	a.applySyncedState(state, time.Now())
	if !reflect.DeepEqual(a.Settings.Shortcuts, local) {
		t.Fatal("sync replaced this device's key bindings")
	}
}

func TestPaneFocusCanLeaveConnectingFailedAndClosedSessions(t *testing.T) {
	a, conn := testFileManagerApp(t, t.TempDir())
	a.WindowOptions("linux")
	original := a.Active
	a.Sessions = append(a.Sessions, domain.Session{ID: "remote", Title: "Remote", RootID: original, Status: domain.SessionConnecting})
	layout := &domain.Pane{SessionID: original}
	domain.SplitPaneToward(&layout, original, "remote", domain.PaneRight)
	a.splitTrees[original] = layout
	a.Active, a.pendingTerminalFocus = "remote", "remote"
	tt := ui.NewTester(a.View, 1180, 760)
	if a.pendingTerminalFocus != "" {
		t.Fatal("connecting pane retained an unfulfillable focus request")
	}
	pressShortcut(tt, a.shortcuts()[domain.ShortcutFocusLeft])
	tt.Type("local")
	waitShortcutInput(t, conn, "local")
	if a.Active != original {
		t.Fatal("cannot navigate back from a connecting pane")
	}
	a.setSessionError("remote", "Offline")
	pressShortcut(tt, a.shortcuts()[domain.ShortcutFocusRight])
	if a.Active != "remote" || a.pendingTerminalFocus != "" {
		t.Fatal("failed connection cannot receive pane navigation focus")
	}
	pressShortcut(tt, a.shortcuts()[domain.ShortcutFocusLeft])
	if a.Active != original {
		t.Fatal("failed connection trapped input focus")
	}
	a.pendingTerminalFocus = "remote"
	a.CloseSession("remote")
	tt.Frame()
	if a.pendingTerminalFocus != "" || a.Active != original {
		t.Fatal("closing a pending pane left a stale focus request")
	}
}

func TestCustomSidebarShortcutAndAIInputScope(t *testing.T) {
	a, _ := testFileManagerApp(t, t.TempDir())
	a.WindowOptions("linux")
	if !a.setShortcut(domain.ShortcutSidebar, domain.Shortcut{Key: "F9"}, false) {
		t.Fatal("cannot rebind the navigation shortcut")
	}
	tt := ui.NewTester(a.View, 1180, 760)
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyB)
	if a.Settings.SidebarHidden {
		t.Fatal("the retired navigation binding remains active")
	}
	tt.Key(0, ui.KeyF9)
	if !a.Settings.SidebarHidden {
		t.Fatal("the custom navigation binding did not run")
	}
	tt.Key(0, ui.KeyF9)
	a.ToggleAI()
	tt.Frame()
	if err := tt.Click("AI prompt"); err != nil {
		t.Fatal(err)
	}
	pressShortcut(tt, a.shortcuts()[domain.ShortcutMonitor])
	pressShortcut(tt, a.shortcuts()[domain.ShortcutSplitRight])
	pressShortcut(tt, a.shortcuts()[domain.ShortcutClosePane])
	tt.Type("my prompt")
	if a.monitorOpen || len(a.Sessions) != 1 || a.aiPrompt != "my prompt" {
		t.Fatal("terminal actions intercepted the AI input")
	}
}

func TestNavigatingAwayDismissesTheShortcutRecorder(t *testing.T) {
	a := New()
	a.WindowOptions("linux")
	a.Section, a.settingsShortcuts = SectionSettings, true
	a.shortcutEdit = shortcutEditor{Open: true, Action: domain.ShortcutMonitor}
	tt := ui.NewTester(a.View, 1000, 760)
	a.Section = SectionHosts // A native menu, deep link or control command.
	tt.Frame()
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyB)
	if a.shortcutEdit.Open || !a.Settings.SidebarHidden {
		t.Fatal("a hidden recorder retained the application's shortcuts")
	}
}

func TestShortcutPageSnapshots(t *testing.T) {
	for _, tc := range []struct {
		name     string
		language string
		platform string
		width    int
		dark     bool
		editor   bool
	}{
		{"shortcuts-light.png", domain.LanguageEnglish, "linux", 1180, false, false},
		{"shortcuts-zh-narrow-dark.png", domain.LanguageChinese, "windows", 860, true, false},
		{"shortcuts-recorder-zh.png", domain.LanguageChinese, "darwin", 1000, false, true},
	} {
		a := newTestApp()
		a.WindowOptions(tc.platform)
		a.Section, a.settingsShortcuts = SectionSettings, true
		a.Settings.Language = tc.language
		tt := ui.NewTesterWith(a.View, tc.width, 760, ui.TesterOptions{Dark: tc.dark})
		if tc.editor {
			if err := tt.Click(a.T("Edit shortcut for %s", a.T("Toggle system monitor"))); err != nil {
				t.Fatal(err)
			}
			tt.Key(ui.Super|ui.Shift, ui.KeyB)
			if !tt.HasText(a.T("This shortcut is already assigned to %s.", a.T("Toggle sidebar"))) {
				t.Fatal("localized conflict was not rendered")
			}
		}
		file, err := os.Create(filepath.Join("testdata", tc.name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, tt.Image()); err != nil {
			file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
