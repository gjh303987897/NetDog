package app

import (
	"io"
	"math"
	"sync"
	"testing"
	"time"

	terminal "github.com/egoist/mygo/netdogterm"
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/theme"
)

func terminalWorkspaceTestView(a *App, colors theme.Palette) func(*ui.Context) {
	return func(c *ui.Context) {
		body := ui.Box(c).Fill()
		size := a.measurePaneViewport(c, body)
		body.Children(func() { a.terminalWorkspace(c, colors, size) })
		a.paneLimitNotification(c)
		a.notificationViewport(c, 0)
	}
}

func paneMotionFixture() *App {
	a := New()
	a.Sessions = []domain.Session{
		{ID: "a", Title: "First", Status: domain.SessionConnecting},
		{ID: "b", Title: "Second", RootID: "a", Status: domain.SessionConnecting},
	}
	a.Active = "a"
	a.splitTrees["a"] = &domain.Pane{Direction: domain.SplitVertical, Percent: 65,
		Children: []*domain.Pane{{SessionID: "a"}, {SessionID: "b"}}}
	return a
}

func paneRect(t *testing.T, tt *ui.Tester, title string) ui.Rect {
	t.Helper()
	r, ok := tt.Find("Terminal pane " + title)
	if !ok {
		t.Fatalf("pane %q is missing", title)
	}
	return r
}

func nearPaneRect(first, second ui.Rect) bool {
	return math.Abs(float64(first.X-second.X)) < 1 &&
		math.Abs(float64(first.Y-second.Y)) < 1 &&
		math.Abs(float64(first.W-second.W)) < 1 &&
		math.Abs(float64(first.H-second.H)) < 1
}

func TestPaneSwapMotionIsContinuousAndSettles(t *testing.T) {
	for _, style := range []domain.UIStyle{domain.UIStyleClassic, domain.UIStyleGlass} {
		t.Run(string(style), func(t *testing.T) {
			a := paneMotionFixture()
			a.Settings.UIStyle = style
			_, colors := a.appearance(false)
			tt := ui.NewTester(terminalWorkspaceTestView(a, colors), 800, 600)
			start := paneRect(t, tt, "First")
			a.swapPane("a", domain.PaneRight)
			tt.Frame()
			if !nearPaneRect(paneRect(t, tt, "First"), start) || !tt.FramePending() {
				t.Fatal("swap jumped directly to its destination")
			}
			tt.Advance(90 * time.Millisecond)
			tt.Frame()
			middle := paneRect(t, tt, "First")
			if middle.X <= start.X+1 || middle.X >= 520 || middle.W >= start.W {
				t.Fatalf("swap did not interpolate position and size: start=%+v middle=%+v", start, middle)
			}
			// Reverse before the first move has settled, from its current pose.
			a.swapPane("a", domain.PaneLeft)
			tt.Frame()
			if !nearPaneRect(paneRect(t, tt, "First"), middle) {
				t.Fatal("reversing a swap teleported the pane")
			}
			tt.Advance(time.Second)
			tt.Frame()
			if !nearPaneRect(paneRect(t, tt, "First"), start) || tt.FramePending() {
				t.Fatal("pane motion did not settle or kept scheduling frames")
			}
		})
	}
}

func TestPaneMotionHonorsReducedMotionAndWindowResize(t *testing.T) {
	a := paneMotionFixture()
	_, colors := a.appearance(false)
	tt := ui.NewTester(terminalWorkspaceTestView(a, colors), 1000, 600)
	a.swapPane("a", domain.PaneRight)
	tt.Frame()
	tt.Advance(40 * time.Millisecond)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled := paneRect(t, tt, "First")
	if settled.X < 640 || tt.FramePending() {
		t.Fatalf("Reduce Motion did not settle the swap: %+v", settled)
	}
	a.swapPane("a", domain.PaneLeft)
	tt.Frame()
	if r := paneRect(t, tt, "First"); r.X > 1 || tt.FramePending() {
		t.Fatal("Reduce Motion animated a new swap")
	}
	tt.SetPreferences(ui.Preferences{})
	if tt.FramePending() {
		t.Fatal("restoring motion replayed the previous swap")
	}
	tt.SetSize(1200, 700)
	if r := paneRect(t, tt, "First"); r.W < 770 || r.H != 700 || tt.FramePending() {
		t.Fatalf("resizing the window animated or failed to lay out the pane: %+v", r)
	}
}

func TestSplittingAndCollapsingPaneAnimateSurvivingSession(t *testing.T) {
	a := New()
	a.Sessions = []domain.Session{{ID: "a", Title: "First", Status: domain.SessionConnecting}}
	a.Active = "a"
	_, colors := a.appearance(false)
	tt := ui.NewTester(terminalWorkspaceTestView(a, colors), 800, 600)
	start := paneRect(t, tt, "First")
	a.Sessions = append(a.Sessions, domain.Session{ID: "b", Title: "Second", RootID: "a", Status: domain.SessionConnecting})
	root := &domain.Pane{SessionID: "a"}
	domain.SplitPaneToward(&root, "a", "b", domain.PaneLeft)
	a.splitTrees["a"] = root
	tt.Frame()
	if !nearPaneRect(paneRect(t, tt, "First"), start) {
		t.Fatal("the existing pane jumped when split")
	}
	tt.Advance(90 * time.Millisecond)
	tt.Frame()
	middle := paneRect(t, tt, "First")
	if middle.X <= 1 || middle.X >= 399 || middle.W >= start.W || middle.W <= 399 {
		t.Fatalf("split did not animate the surviving session: %+v", middle)
	}
	tt.Advance(time.Second)
	a.CloseSession("b")
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if !nearPaneRect(paneRect(t, tt, "First"), start) || tt.HasText("Terminal pane Second") || tt.FramePending() {
		t.Fatal("closing a split retained a ghost or failed to expand the surviving pane")
	}
}

func TestNewWorkspacePanesAnimateTheirOwnEntry(t *testing.T) {
	for _, tc := range []struct {
		action domain.ShortcutAction
		label  string
	}{
		{domain.ShortcutSplitLeft, "Terminal pane New terminal"},
		{domain.ShortcutFileManager, "File manager pane"},
		{domain.ShortcutMonitor, "System monitor pane"},
	} {
		t.Run(string(tc.action), func(t *testing.T) {
			a, _ := testFileManagerApp(t, t.TempDir())
			a.Sessions[0].HostID = "test-local"
			a.Hosts = []domain.Host{{ID: "test-local", Label: "New terminal", Protocol: domain.ProtocolLocal}}
			tt := ui.NewTester(a.View, 1320, 820)
			original := paneRect(t, tt, "Local files")
			bounds := func() ui.Rect {
				t.Helper()
				r, ok := tt.Find(tc.label)
				if !ok {
					t.Fatalf("new pane %q is missing", tc.label)
				}
				return r
			}
			a.runTerminalShortcut(tc.action)
			tt.Frame()
			start := bounds()
			if !nearPaneRect(paneRect(t, tt, "Local files"), original) {
				t.Fatal("creating a pane jumped the existing terminal to its new position")
			}
			tt.Advance(90 * time.Millisecond)
			tt.Frame()
			middle := bounds()
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			settled := bounds()
			if start.W >= middle.W || middle.W >= settled.W ||
				start.H >= middle.H || middle.H >= settled.H {
				t.Fatalf("new pane did not expand with the split: start=%+v middle=%+v settled=%+v", start, middle, settled)
			}
			if next := paneRect(t, tt, "Local files"); next.X <= original.X || settled.X+settled.W > next.X {
				t.Fatalf("new pane did not settle to the left of the existing one: %+v / %+v", settled, next)
			}
			tt.SetPreferences(ui.Preferences{})
			tt.Advance(time.Second)
			tt.Frame()
			if !nearPaneRect(bounds(), settled) {
				t.Fatal("turning motion back on replayed the entry")
			}
		})
	}
}

type paneResizeConn struct {
	*fileManagerTestConn
	resizeMu sync.Mutex
	sizes    [][2]int
	changed  chan struct{}
}

func (c *paneResizeConn) Resize(cols, rows int) error {
	c.resizeMu.Lock()
	c.sizes = append(c.sizes, [2]int{cols, rows})
	c.resizeMu.Unlock()
	select {
	case c.changed <- struct{}{}:
	default:
	}
	return nil
}

func TestPaneAnimationDoesNotResizePTYEveryFrame(t *testing.T) {
	a := paneMotionFixture()
	r, w := io.Pipe()
	conn := &paneResizeConn{fileManagerTestConn: &fileManagerTestConn{reader: r, writer: w}, changed: make(chan struct{}, 32)}
	options := a.terminalOptions("a")
	options.Conn = conn
	term, err := terminal.New(options)
	if err != nil {
		t.Fatal(err)
	}
	a.terminals["a"] = term
	t.Cleanup(func() { _ = term.Close() })
	_, colors := a.appearance(false)
	tt := ui.NewTester(terminalWorkspaceTestView(a, colors), 800, 600)
	waitResize := func() {
		t.Helper()
		select {
		case <-conn.changed:
		case <-time.After(2 * time.Second):
			t.Fatal("terminal did not receive its destination size")
		}
	}
	waitResize()
	conn.resizeMu.Lock()
	before := len(conn.sizes)
	conn.resizeMu.Unlock()
	a.swapPane("a", domain.PaneRight)
	tt.Frame()
	waitResize()
	cols, rows := term.Size()
	for range 30 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		if nextCols, nextRows := term.Size(); nextCols != cols || nextRows != rows {
			t.Fatal("animation changed the terminal grid between frames")
		}
	}
	conn.resizeMu.Lock()
	resizes := len(conn.sizes) - before
	conn.resizeMu.Unlock()
	if resizes != 1 {
		t.Fatalf("swap sent %d PTY resizes instead of one", resizes)
	}
	a.focusPane(domain.PaneLeft)
	tt.Frame()
	tt.Advance(160 * time.Millisecond)
	tt.Frame()
	conn.resizeMu.Lock()
	defer conn.resizeMu.Unlock()
	if len(conn.sizes)-before != 1 {
		t.Fatal("changing focus resized a terminal because its border changed")
	}
}

func TestPaneDividerDragIsImmediateAndDoubleClickRestoresHalf(t *testing.T) {
	for _, direction := range []domain.SplitDirection{domain.SplitVertical, domain.SplitHorizontal} {
		t.Run(string(direction), func(t *testing.T) {
			a := paneMotionFixture()
			root := a.splitTrees["a"]
			root.Direction = direction
			_, colors := a.appearance(false)
			tt := ui.NewTester(terminalWorkspaceTestView(a, colors), 1240, 720)
			r, ok := tt.Find("Divider")
			if !ok {
				t.Fatal("split divider is missing")
			}
			info, ok := tt.Access("Divider")
			if !ok || info.Role != ui.RoleSplitter ||
				info.Vertical != (direction == domain.SplitVertical) ||
				info.Horizontal != (direction == domain.SplitHorizontal) {
				t.Fatal("divider reports the wrong orientation to assistive technology")
			}
			x, y := r.X+r.W/2, r.Y+r.H/2
			dx, dy := float32(80), float32(0)
			if direction == domain.SplitHorizontal {
				dx, dy = 0, 80
			}
			tt.Press(x, y)
			tt.Move(x+dx, y+dy)
			if root.Percent < 68 || tt.FramePending() {
				t.Fatal("divider did not follow the pointer immediately")
			}
			tt.Release(x+dx, y+dy)
			tt.Advance(time.Second)
			tt.Frame()
			if err := tt.Click("Divider"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("Divider"); err != nil {
				t.Fatal(err)
			}
			if math.Abs(float64(root.Percent-50)) > .01 {
				t.Fatalf("double click did not reset the divider: %v", root.Percent)
			}
		})
	}
}
