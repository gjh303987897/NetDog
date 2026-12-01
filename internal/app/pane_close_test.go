package app

import (
	"io"
	"os"
	"reflect"
	"testing"
	"time"

	terminal "github.com/egoist/mygo/netdogterm"
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/store"
)

func addCloseTestPane(t *testing.T, a *App, rootID string) *fileManagerTestConn {
	t.Helper()
	a.Sessions = append(a.Sessions, domain.Session{
		ID: "child", RootID: rootID, Title: "Child", Local: true, Status: domain.SessionConnected,
	})
	reader, writer := io.Pipe()
	conn := &fileManagerTestConn{reader: reader, writer: writer}
	options := a.terminalOptions("child")
	options.Conn = conn
	term, err := terminal.New(options)
	if err != nil {
		t.Fatal(err)
	}
	a.terminals["child"] = term
	return conn
}

func TestClosePaneShortcutKeepsOtherSessionsAndFocus(t *testing.T) {
	for _, platform := range []string{"linux", "windows", "darwin"} {
		for _, closeRoot := range []bool{false, true} {
			name := platform + "/child"
			if closeRoot {
				name = platform + "/root"
			}
			t.Run(name, func(t *testing.T) {
				a, rootConn := testFileManagerApp(t, t.TempDir())
				a.WindowOptions(platform)
				rootID := a.Active
				childConn := addCloseTestPane(t, a, rootID)
				rootTerm, childTerm := a.terminals[rootID], a.terminals["child"]
				a.Sessions = append(a.Sessions, domain.Session{ID: "neighbor", Title: "Neighbor", Status: domain.SessionConnecting})
				layout := &domain.Pane{SessionID: rootID}
				domain.SplitPaneToward(&layout, rootID, "child", domain.PaneRight)
				layout.Percent = 65
				a.splitTrees[rootID] = layout
				target, survivor, survivorConn, survivorTerm := "child", rootID, rootConn, rootTerm
				if closeRoot {
					target, survivor, survivorConn, survivorTerm = rootID, "child", childConn, childTerm
				}
				a.Active, a.pendingTerminalFocus = target, target
				tt := ui.NewTester(a.View, 1000, 700)
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				binding := a.shortcuts()[domain.ShortcutClosePane]
				if err := tt.Click("Search hosts"); err != nil {
					t.Fatal(err)
				}
				pressShortcut(tt, binding)
				if len(a.Sessions) != 3 {
					t.Fatal("search input closed a terminal")
				}
				a.SelectSession(target)
				tt.Frame()
				pressShortcut(tt, binding)
				if len(a.Sessions) != 2 || a.Active != survivor || a.terminals[target] != nil ||
					a.terminals[survivor] != survivorTerm || len(a.splitTrees) != 0 || !tt.Focused("Terminal") {
					t.Fatal("closing a pane lost a surviving session, layout or input focus")
				}
				if _, found := a.session(target); found {
					t.Fatal("closed pane remains in the session list")
				}
				session, _ := a.session(survivor)
				if session.RootID != "" {
					t.Fatal("the last pane was not promoted to an ordinary tab")
				}
				mods, key := shortcutKey(binding)
				tt.KeyRepeat(mods, key)
				if len(a.Sessions) != 2 {
					t.Fatal("holding the shortcut closed another terminal")
				}
				tt.Type("still-running")
				waitShortcutInput(t, survivorConn, "still-running")
				pressShortcut(tt, binding)
				if len(a.Sessions) != 1 || a.Active != "neighbor" || a.terminals[survivor] != nil {
					t.Fatal("closing the final pane did not focus the neighboring tab")
				}
				pressShortcut(tt, binding)
				if len(a.Sessions) != 0 || a.Active != "" || a.pendingTerminalFocus != "" ||
					!tt.HasText("New local terminal") {
					t.Fatal("closing the last tab did not leave a usable empty workspace")
				}
				pressShortcut(tt, a.shortcuts()[domain.ShortcutNewTerminal])
				if len(a.Sessions) != 1 {
					t.Fatal("a new terminal cannot be opened after closing the last tab")
				}
			})
		}
	}
}

func TestCloseRootPanePromotesInPlaceAndPersistsNestedLayout(t *testing.T) {
	a := New()
	a.Sessions = []domain.Session{
		{ID: "before", Title: "Before"},
		{ID: "root", Title: "Root", CustomTitle: "Deploy workspace"},
		{ID: "after", Title: "After"},
		{ID: "b", RootID: "root", Title: "B"},
		{ID: "c", RootID: "root", Title: "C"},
		{ID: "d", RootID: "root", Title: "D"},
	}
	root := &domain.Pane{Direction: domain.SplitVertical, Percent: 63, Children: []*domain.Pane{
		{Direction: domain.SplitHorizontal, Percent: 31, Children: []*domain.Pane{{SessionID: "root"}, {SessionID: "b"}}},
		{Direction: domain.SplitHorizontal, Percent: 27, Children: []*domain.Pane{{SessionID: "c"}, {SessionID: "d"}}},
	}}
	a.splitTrees["root"] = root
	a.Active = "c" // Closing another pane must preserve the user's active session.
	extra := a.extension("c")
	extra.MarkdownName = "Surviving preview"
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.store = s
	a.closePane("root")
	want := []domain.Session{
		{ID: "before", Title: "Before"}, {ID: "b", Title: "B", CustomTitle: "Deploy workspace"}, {ID: "after", Title: "After"},
		{ID: "c", RootID: "b", Title: "C"}, {ID: "d", RootID: "b", Title: "D"},
	}
	layout := a.splitTrees["b"]
	if !reflect.DeepEqual(a.Sessions, want) || a.Active != "c" || a.splitTrees["root"] != nil ||
		layout == nil || layout.Percent != 63 || layout.Children[1].Percent != 27 ||
		!reflect.DeepEqual(domain.PaneSessions(layout), []string{"b", "c", "d"}) ||
		a.terminalExtensions["c"] != extra || extra.MarkdownName != "Surviving preview" {
		t.Fatal("promotion moved the tab, changed survivors or lost nested proportions")
	}
	saved, found, err := s.Load()
	if err != nil || !found || !reflect.DeepEqual(saved.OpenTabs, want) ||
		!reflect.DeepEqual(saved.Layouts["b"], layout) || saved.Layouts["root"] != nil {
		t.Fatalf("promoted sessions/layout were not persisted: %v", err)
	}
	a.closePane("c")
	if !reflect.DeepEqual(domain.PaneSessions(a.splitTrees["b"]), []string{"b", "d"}) || a.Active != "d" {
		t.Fatal("closing a focused nested pane did not select its visual neighbor")
	}
	a.CloseSession("b")
	if len(a.Sessions) != 2 || a.Active != "after" || len(a.splitTrees) != 0 {
		t.Fatal("closing a promoted tab did not release the rest of its workspace")
	}
}

func TestCloseRootPaneAfterSwapKeepsRemainingSession(t *testing.T) {
	a := paneMotionFixture()
	if !domain.SwapPanes(a.splitTrees["a"], "a", "b") {
		t.Fatal("could not swap panes")
	}
	a.closePane("a")
	if len(a.Sessions) != 1 || a.Sessions[0].ID != "b" || a.Sessions[0].RootID != "" ||
		a.Active != "b" || len(a.splitTrees) != 0 || a.pendingTerminalFocus != "b" {
		t.Fatal("closing a moved root pane did not preserve and focus its remaining session")
	}
}

func TestClosePaneSaveFailurePreservesLiveSessionAndLayout(t *testing.T) {
	for _, split := range []bool{false, true} {
		a, conn := testFileManagerApp(t, t.TempDir())
		id, term := a.Active, a.terminals[a.Active]
		if split {
			addCloseTestPane(t, a, id)
			root := &domain.Pane{SessionID: id}
			domain.SplitPaneToward(&root, id, "child", domain.PaneRight)
			a.splitTrees[id] = root
		}
		beforeSessions := append([]domain.Session(nil), a.Sessions...)
		beforeLayout := domain.NormalizePane(a.splitTrees[id])
		s, err := store.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		a.store = s
		if err := os.Mkdir(s.Path()+".tmp", 0o700); err != nil {
			t.Fatal(err)
		}
		a.closePane(id)
		if a.Active != id || a.terminals[id] != term || !reflect.DeepEqual(a.Sessions, beforeSessions) ||
			!reflect.DeepEqual(a.splitTrees[id], beforeLayout) || a.SaveError() == nil || a.notice.Empty() {
			t.Fatal("failed save ended a live session or changed its layout")
		}
		tt := ui.NewTester(a.View, 1000, 700)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Type("still-open")
		waitShortcutInput(t, conn, "still-open")
	}
}

func TestClosePaneFromFileManagerPreservesShellThenReleasesOwnedResources(t *testing.T) {
	a, conn := testFileManagerApp(t, t.TempDir())
	id := a.Active
	a.openFileManager(id)
	manager := waitManager(t, a, id)
	a.extension(id).MarkdownName = "Owned preview"
	tt := ui.NewTester(a.View, 1000, 700)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	pressShortcut(tt, a.shortcuts()[domain.ShortcutClosePane])
	if a.fileManagers[id] != nil || a.terminals[id] == nil || a.terminalExtensions[id] == nil ||
		len(a.Sessions) != 1 || !tt.Focused("Terminal") {
		t.Fatal("closing the focused file-manager pane affected its original terminal")
	}
	pressShortcut(tt, a.shortcuts()[domain.ShortcutClosePane])
	if a.fileManagers[id] != nil || a.terminals[id] != nil || a.terminalExtensions[id] != nil || len(a.Sessions) != 0 {
		t.Fatal("closed terminal retained file-manager, terminal or formatted output state")
	}
	select {
	case <-manager.session.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("closing the pane did not stop its file-manager session")
	}
	conn.mu.Lock()
	defer conn.mu.Unlock()
	if conn.sent != "" {
		t.Fatal("the close shortcut was sent to the original shell")
	}
}

func TestClosePaneShortcutCanBeRecordedDisabledAndUsedFromMenu(t *testing.T) {
	for _, language := range []string{domain.LanguageEnglish, domain.LanguageChinese} {
		t.Run(language, func(t *testing.T) {
			a, _ := testFileManagerApp(t, t.TempDir())
			a.WindowOptions("linux")
			a.Settings.Language = language
			a.ApplyLanguage()
			a.Sessions = append(a.Sessions, domain.Session{ID: "neighbor", Title: "Neighbor", Status: domain.SessionConnecting})
			s, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			a.store = s
			a.Section, a.settingsShortcuts = SectionSettings, true
			tt := ui.NewTester(a.View, 1000, 760)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			label := a.T("Close current pane")
			if err := tt.Click(a.T("Edit shortcut for %s", label)); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyF7)
			if err := tt.Click(a.T("Save shortcut")); err != nil {
				t.Fatal(err)
			}
			saved, _, err := s.Load()
			if err != nil || saved.Settings.Shortcuts[domain.ShortcutClosePane] != (domain.Shortcut{Key: "F7"}) {
				t.Fatal("custom close shortcut was not saved")
			}
			a.SelectSession(a.Active)
			tt.Frame()
			pressShortcut(tt, domain.DefaultShortcuts("linux")[domain.ShortcutClosePane])
			if len(a.Sessions) != 2 {
				t.Fatal("the previous default remained active")
			}
			tt.Key(0, ui.KeyF7)
			if len(a.Sessions) != 1 || a.Active != "neighbor" {
				t.Fatal("the custom close shortcut did not close the active terminal")
			}
			if !a.setShortcut(domain.ShortcutClosePane, domain.Shortcut{}, false) {
				t.Fatal("close shortcut cannot be disabled")
			}
			tt.Frame()
			tt.Key(0, ui.KeyF7)
			if len(a.Sessions) != 1 {
				t.Fatal("disabled shortcut still closed the terminal")
			}
			if err := tt.RightClick("Neighbor"); err != nil {
				t.Fatal(err)
			}
			if err := tt.ChooseMenuItem(label); err != nil {
				t.Fatal(err)
			}
			if len(a.Sessions) != 0 {
				t.Fatal("the tab menu cannot close the current terminal")
			}
		})
	}
}
