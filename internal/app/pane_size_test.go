package app

import (
	"math"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

func TestNestedSplitUsesOnlyTargetPaneSpace(t *testing.T) {
	for _, action := range []domain.ShortcutAction{domain.ShortcutSplitRight, domain.ShortcutSplitDown} {
		t.Run(string(action), func(t *testing.T) {
			a := New()
			a.WindowOptions("windows")
			a.Hosts = []domain.Host{{
				ID: "remote", Label: "Remote", Hostname: "remote.example",
				Protocol: domain.ProtocolSSH, JumpHostID: "missing-jump",
			}}
			a.Sessions = []domain.Session{{ID: "root", Title: "Original", HostID: "remote", Status: domain.SessionConnecting}}
			a.Active = "root"
			minimum := a.terminalMinimum()
			// Four minimum-sized panes fit in the workspace, but splitting the
			// last quarter again would require moving an existing divider.
			width, height := int(sidebarWidth+4.5*minimum.width+16), int(4.5*minimum.height+64)
			tt := ui.NewTester(a.View, width, height)
			tt.SetScale(1.25)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})

			split := a.shortcuts()[action]
			pressShortcut(tt, split)
			a.renameSession(a.Active, "Second")
			tt.Frame()
			original := paneRect(t, tt, "Original")
			pressShortcut(tt, split)
			a.renameSession(a.Active, "Third")
			tt.Frame()
			if got := paneRect(t, tt, "Original"); !nearPaneRect(got, original) {
				t.Fatalf("splitting the second pane moved or resized the original: %+v to %+v", original, got)
			}
			root := a.splitTrees["root"]
			before := slices.Clone(a.Sessions)
			leaves := domain.PaneSessions(root)
			active := a.Active
			if len(leaves) != 3 || len(before) != 3 || active == "root" {
				t.Fatalf("expected three panes in one tab, got %v", leaves)
			}
			bounds := make(map[string]ui.Rect, len(before))
			for _, session := range before {
				r := paneRect(t, tt, session.Title)
				minimum := a.paneMinimum(session.ID)
				if r.W+0.5 < minimum.width || r.H+0.5 < minimum.height {
					t.Fatalf("pane %s is below minimum: %v", session.Title, r)
				}
				bounds[session.Title] = r
			}

			checkBounds := func() {
				t.Helper()
				for title, previous := range bounds {
					if got := paneRect(t, tt, title); !nearPaneRect(got, previous) {
						t.Errorf("pane %s moved or resized: %+v to %+v", title, previous, got)
					}
				}
			}
			pressShortcut(tt, split)
			checkBounds()
			if !tt.HasText("This pane is too small to split.") || a.Active != active ||
				!slices.Equal(a.Sessions, before) || !slices.Equal(domain.PaneSessions(root), leaves) {
				t.Fatal("rejected split changed the sessions or failed to show an explanation")
			}
			button, found := tt.Find("Open in new tab")
			if !found || button.X+button.W < float32(width)-70 || button.Y+button.H < float32(height)-55 {
				t.Fatalf("split action did not appear at the bottom right: %+v", button)
			}
			if err := tt.Click("Dismiss notification"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if tt.HasText("This pane is too small to split.") {
				t.Fatal("dismissed split notification came back without another split attempt")
			}
			pressShortcut(tt, split)
			if err := tt.Click("Open in new tab"); err != nil {
				t.Fatal(err)
			}
			tab, ok := a.session(a.Active)
			if !ok || a.Active == active || len(a.Sessions) != 4 || tab.RootID != "" ||
				tab.Local || tab.HostID != "remote" || tab.Error != domain.ErrJumpHostMissing.Error() ||
				!slices.Equal(domain.PaneSessions(root), leaves) {
				t.Fatalf("new tab did not reuse the SSH target and its jump route: %+v", tab)
			}
			if err := tt.Click("Original"); err != nil {
				t.Fatal(err)
			}
			checkBounds()
		})
	}
}

func TestPaneMinimumPreservesTerminalGridAtFractionalScale(t *testing.T) {
	a, _ := testFileManagerApp(t, t.TempDir())
	id := a.Active
	a.Sessions = append(a.Sessions,
		domain.Session{ID: "right", Title: "Right", RootID: id},
		domain.Session{ID: "below", Title: "Below", RootID: id},
	)
	root := &domain.Pane{SessionID: id}
	domain.SplitPaneToward(&root, id, "right", domain.PaneRight)
	domain.SplitPaneToward(&root, id, "below", domain.PaneDown)
	root.Percent, root.Children[0].Percent = 5, 5
	a.splitTrees[id] = root
	_, colors := a.appearance(false)
	tt := ui.NewTester(terminalWorkspaceTestView(a, colors), 900, 650)
	tt.SetScale(1.25)
	cols, rows := a.terminals[id].Size()
	if cols < 40 || rows < 8 {
		t.Fatalf("smallest allowed pane has a %d×%d grid", cols, rows)
	}
}

func TestPaneDividerClampsNestedPanesAndRestoresAfterResize(t *testing.T) {
	a := paneMotionFixture()
	a.Sessions = append(a.Sessions, domain.Session{ID: "c", Title: "Third", RootID: "a", Status: domain.SessionConnecting})
	root := a.splitTrees["a"]
	domain.SplitPaneToward(&root, "b", "c", domain.PaneRight)
	_, colors := a.appearance(false)
	tt := ui.NewTester(terminalWorkspaceTestView(a, colors), 1260, 650)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	minimum := a.paneMinimum("a").width
	assertFit := func() {
		t.Helper()
		for _, title := range []string{"First", "Second", "Third"} {
			if got := paneRect(t, tt, title); got.W+0.5 < minimum {
				t.Errorf("%s below minimum pane width: %+v", title, got)
			}
		}
	}
	assertFit() // The restored preference was 65%, which must be clamped.
	r := paneRect(t, tt, "First")
	x, y := r.X+r.W+0.5, r.Y+r.H/2
	tt.Press(x, y)
	tt.Move(x-110, y)
	tt.Release(x-110, y)
	assertFit()
	dragged := root.Percent
	if dragged >= 45 {
		t.Fatalf("divider did not move away from the clamped edge: %f", dragged)
	}
	for range 50 {
		tt.Key(0, ui.KeyRight)
	}
	assertFit()
	if root.Percent <= dragged {
		t.Fatal("keyboard adjustment did not move the divider")
	}
	saved := root.Percent
	tt.SetSize(620, 420)
	first, last := paneRect(t, tt, "First"), paneRect(t, tt, "Third")
	if first.W < 150 || last.W < 150 || last.X+last.W > 620.5 || root.Percent != saved {
		t.Fatalf("resizing caused overflow, an unusable pane, or a saved ratio change: %+v / %+v", first, last)
	}
	tt.SetSize(1450, 750)
	assertFit()
	if got := paneRect(t, tt, "First").W; math.Abs(float64(got-1449*saved/100)) > 0.5 || root.Percent != saved {
		t.Fatalf("preferred ratio did not return after expanding: width=%f, ratio=%f", got, root.Percent)
	}
}

func TestToolPanesRespectAvailableSpace(t *testing.T) {
	a, _ := testFileManagerApp(t, t.TempDir())
	width := int(sidebarWidth + a.terminalMinimum().width + a.toolMinimum(toolMonitor).width - 16)
	tt := ui.NewTester(a.View, width, 520)
	for _, tool := range []struct {
		action  domain.ShortcutAction
		message string
	}{
		{domain.ShortcutFileManager, "Not enough space to open the file manager."},
		{domain.ShortcutMonitor, "Not enough space to open the system monitor."},
	} {
		pressShortcut(tt, a.shortcuts()[tool.action])
		if !tt.HasText(tool.message) || len(a.toolPanes) != 0 || len(a.fileManagers) != 0 || len(a.monitorRuns) != 0 {
			t.Fatalf("%s started a tool or failed to explain the space limit", tool.action)
		}
	}
	tt.SetSize(1180, 760)
	pressShortcut(tt, a.shortcuts()[domain.ShortcutFileManager])
	if len(a.toolPanes) != 1 || len(a.fileManagers) != 1 {
		t.Fatal("the file manager did not open when there was enough space")
	}
}

func TestPaneSwapRejectsLayoutThatWouldCompressTerminals(t *testing.T) {
	a := paneMotionFixture()
	// The monitor stays to the left of the two vertically stacked terminals.
	root := &domain.Pane{SessionID: "a"}
	domain.SplitPaneToward(&root, "a", "monitor", domain.PaneLeft)
	domain.SplitPaneToward(&root, "a", "b", domain.PaneDown)
	a.splitTrees["a"] = root
	a.toolPanes["monitor"] = workspaceTool{owner: "a", kind: toolMonitor, scroll: &ui.ScrollState{}}
	_, colors := a.appearance(false)
	width := int(2 * a.terminalMinimum().width)
	tt := ui.NewTester(terminalWorkspaceTestView(a, colors), width, 560)
	a.swapPane("monitor", domain.PaneRight)
	tt.Frame()
	if got := domain.PaneSessions(root); !slices.Equal(got, []string{"monitor", "a", "b"}) ||
		!tt.HasText("Not enough space to swap these panes.") {
		t.Fatalf("swap changed the layout or did not explain the space limit: %v", got)
	}
}
