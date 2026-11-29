package app

import (
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/store"
)

func TestSwapShortcutsKeepSessionsAndInputFocus(t *testing.T) {
	for _, platform := range []string{"linux", "windows", "darwin"} {
		t.Run(platform, func(t *testing.T) {
			for _, tc := range []struct {
				direction domain.PaneDirection
				action    domain.ShortcutAction
				opposite  domain.ShortcutAction
			}{
				{domain.PaneLeft, domain.ShortcutSwapLeft, domain.ShortcutSwapRight},
				{domain.PaneRight, domain.ShortcutSwapRight, domain.ShortcutSwapLeft},
				{domain.PaneUp, domain.ShortcutSwapUp, domain.ShortcutSwapDown},
				{domain.PaneDown, domain.ShortcutSwapDown, domain.ShortcutSwapUp},
			} {
				t.Run(string(tc.direction), func(t *testing.T) {
					a, conn := testFileManagerApp(t, t.TempDir())
					a.WindowOptions(platform)
					id, term := a.Active, a.terminals[a.Active]
					a.Sessions = append(a.Sessions, domain.Session{
						ID: "neighbor", Title: "Neighbor", RootID: id, Status: domain.SessionConnecting,
					})
					root := &domain.Pane{SessionID: id}
					domain.SplitPaneToward(&root, id, "neighbor", tc.direction)
					root.Percent = 65
					a.splitTrees[id] = root
					s, err := store.Open(t.TempDir())
					if err != nil {
						t.Fatal(err)
					}
					a.store = s
					before := append([]domain.Session(nil), a.Sessions...)
					oldLayout := domain.NormalizePane(root)
					tt := ui.NewTester(a.View, 1180, 760)
					pressShortcut(tt, a.shortcuts()[tc.action])
					if reflect.DeepEqual(root, oldLayout) || root.Percent != 65 || a.Active != id ||
						a.pendingTerminalFocus != "" || a.terminals[id] != term || !reflect.DeepEqual(a.Sessions, before) {
						t.Fatal("swap changed sessions, lost focus or failed to exchange positions")
					}
					if !tt.Focused("Terminal") {
						t.Fatal("keyboard focus did not follow the moved session")
					}
					tt.Type("during")
					waitShortcutInput(t, conn, "during")
					swapped := domain.NormalizePane(root)
					mods, key := shortcutKey(a.shortcuts()[tc.action])
					tt.KeyRepeat(mods, key)
					pressShortcut(tt, a.shortcuts()[tc.action]) // The current pane is now at that edge.
					if !reflect.DeepEqual(root, swapped) {
						t.Fatal("repeat or an edge swap changed the layout")
					}
					tt.Advance(time.Second)
					tt.Frame()
					tt.Type("after")
					waitShortcutInput(t, conn, "duringafter")
					saved, _, err := s.Load()
					if err != nil || !reflect.DeepEqual(saved.Layouts[id], root) {
						t.Fatalf("swap layout was not saved: %v", err)
					}
					if err := tt.Click("Search hosts"); err != nil {
						t.Fatal(err)
					}
					pressShortcut(tt, a.shortcuts()[tc.opposite])
					if !reflect.DeepEqual(root, swapped) {
						t.Fatal("search input triggered a pane swap")
					}
				})
			}
		})
	}
}

func TestSwapMenuUsesActiveChildAndCanBeCustomizedOrDisabled(t *testing.T) {
	a, _ := testFileManagerApp(t, t.TempDir())
	rootID := a.Active
	a.Sessions = append(a.Sessions, domain.Session{
		ID: "child", RootID: rootID, Title: "Child", Status: domain.SessionConnecting,
	})
	root := &domain.Pane{SessionID: rootID}
	domain.SplitPaneToward(&root, rootID, "child", domain.PaneRight)
	a.splitTrees[rootID] = root
	a.Active, a.pendingTerminalFocus = "child", "child"
	if !a.setShortcut(domain.ShortcutSwapLeft, domain.Shortcut{Key: "F10"}, false) {
		t.Fatal("could not customize a swap binding")
	}
	tt := ui.NewTester(a.View, 1180, 760)
	pressShortcut(tt, domain.DefaultShortcuts(a.windowPlatform)[domain.ShortcutSwapLeft])
	if root.Children[0].SessionID != rootID {
		t.Fatal("the retired swap default remains active")
	}
	tt.Key(0, ui.KeyF10)
	if root.Children[0].SessionID != "child" || a.Active != "child" {
		t.Fatal("custom swap shortcut did not move the focused child")
	}
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.RightClick("Local files"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Swap pane right"); err != nil {
		t.Fatal(err)
	}
	if root.Children[0].SessionID != rootID || a.Active != "child" {
		t.Fatal("tab menu swapped the root instead of the active child")
	}
	if !a.setShortcut(domain.ShortcutSwapLeft, domain.Shortcut{}, false) {
		t.Fatal("could not disable the swap shortcut")
	}
	tt.Frame()
	tt.Key(0, ui.KeyF10)
	if root.Children[0].SessionID != rootID {
		t.Fatal("disabled shortcut still swaps panes")
	}
}

func TestFailedSwapSaveRollsBackAndUnsplitPaneDoesNothing(t *testing.T) {
	a := New()
	a.Sessions = []domain.Session{{ID: "a", Title: "Root"}, {ID: "b", RootID: "a", Title: "Child"}}
	a.Active = "a"
	a.swapPane("a", domain.PaneRight)
	if a.Active != "a" || a.SaveError() != nil {
		t.Fatal("unsplit swap changed state")
	}
	root := &domain.Pane{SessionID: "a"}
	domain.SplitPaneToward(&root, "a", "b", domain.PaneRight)
	a.splitTrees["a"] = root
	before := domain.NormalizePane(root)
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.store = s
	if err := os.Mkdir(s.Path()+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	a.swapPane("a", domain.PaneRight)
	if !reflect.DeepEqual(root, before) || a.Active != "a" || a.SaveError() == nil || a.notice.Empty() {
		t.Fatal("failed save changed the layout or hid its error")
	}
}

func TestSwapPreservesOpenFileManagerAndFormattedOutput(t *testing.T) {
	a, conn := testFileManagerApp(t, t.TempDir())
	id, shell := a.Active, a.terminals[a.Active]
	a.Sessions = append(a.Sessions, domain.Session{ID: "child", RootID: id, Title: "Child", Status: domain.SessionConnecting})
	root := &domain.Pane{SessionID: id}
	domain.SplitPaneToward(&root, id, "child", domain.PaneRight)
	a.splitTrees[id] = root
	extra := a.extension(id)
	extra.MarkdownPath, extra.MarkdownName = "notes.md", "Notes"
	width := int(sidebarWidth + 4*a.terminalMinimum().width + 40)
	tt := ui.NewTester(a.View, width, 760)
	pressShortcut(tt, a.shortcuts()[domain.ShortcutFileManager])
	manager := waitManager(t, a, id)
	tt.Frame()
	pressShortcut(tt, a.shortcuts()[domain.ShortcutSwapRight])
	if a.Active != id || a.fileManagers[id] != manager || a.terminals[id] != shell ||
		a.terminalExtensions[id] != extra || extra.MarkdownPath != "notes.md" || !tt.Focused("File manager") {
		t.Fatal("swap discarded file-manager or formatted output state, or lost its focus")
	}
	tt.Advance(50 * time.Millisecond)
	pressShortcut(tt, a.shortcuts()[domain.ShortcutFileManager])
	tt.Type("shell")
	waitShortcutInput(t, conn, "shell")
	if a.fileManagers[id] != nil || !tt.Focused("Terminal") {
		t.Fatal("cannot return to the original shell during the swap animation")
	}
}

func TestToolPanesSwapAcrossSplitsAndKeepTheirTargets(t *testing.T) {
	a, _ := testFileManagerApp(t, t.TempDir())
	id := a.Active
	a.Sessions = append(a.Sessions, domain.Session{ID: "child", RootID: id, Title: "Child", Status: domain.SessionConnected})
	root := &domain.Pane{SessionID: id}
	domain.SplitPaneToward(&root, id, "child", domain.PaneDown)
	a.splitTrees[id] = root
	a.openFileManager(id)
	files := waitManager(t, a, id)
	stopped := false
	run := seedMonitorPane(a, "child", func() { stopped = true })
	monitorID := a.toolPaneID("child", toolMonitor)

	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.store = s
	tt := ui.NewTester(a.View, 1540, 920)
	rect := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing pane %q", label)
		}
		return r
	}
	initial := rect("System monitor pane")
	a.swapPane(monitorID, domain.PaneUp)
	tt.Frame()
	if !nearPaneRect(rect("System monitor pane"), initial) {
		t.Fatal("monitor jumped across the split instead of animating")
	}
	tt.Advance(time.Second)
	tt.Frame()
	if rect("System monitor pane").Y >= rect("File manager pane").Y || !tt.Focused("System metrics") {
		t.Fatal("monitor and file manager did not exchange positions with focus following the monitor")
	}
	pressShortcut(tt, a.shortcuts()[domain.ShortcutSwapRight])
	tt.Advance(time.Second)
	tt.Frame()
	if rect("System monitor pane").X <= paneRect(t, tt, "Local files").X ||
		!tt.HasText("Current target: Child") || a.monitorRuns["child"] != run || stopped {
		t.Fatal("swapping with the terminal changed the monitor target or interrupted sampling")
	}
	if !tt.Focused("System metrics") || a.fileManagers[id] != files {
		t.Fatal("swapping tools discarded file state or keyboard focus")
	}

	loaded, found, err := s.Load()
	if err != nil || !found {
		t.Fatalf("could not load terminal layout: %v", err)
	}
	if leaves := domain.PaneSessions(loaded.Layouts[id]); !reflect.DeepEqual(leaves, []string{id, "child"}) {
		t.Fatalf("saved layout did not keep just the terminal panes: %v", leaves)
	}

	pressShortcut(tt, a.shortcuts()[domain.ShortcutClosePane])
	if a.monitorRuns["child"] != nil || !stopped || len(a.Sessions) != 2 || a.fileManagers[id] != files {
		t.Fatal("closing the focused monitor affected another pane or kept sampling")
	}
}
