package app

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/theme"
)

type workspacePaneMatch struct{ id string }
type paneSplitKey struct{ pane *domain.Pane }

var workspacePaneAnimation = ui.Animation{
	Spring: ui.SpringOptions{Duration: 240 * time.Millisecond},
}

var paneEntrySettleTime = workspacePaneAnimation.Spring.SettleTime()

func (a *App) focusNewPane(id string) {
	if a.mobile == nil {
		a.openingPanes[id] = time.Time{}
	}
	a.requestPaneFocus(id)
}

func (a *App) animatePaneEntry(c *ui.Context, box ui.Element, id string) {
	started, opening := a.openingPanes[id]
	if !opening {
		return
	}
	// Keep entry time with the pane ID so moving between split containers
	// preserves its current scale. Transform the final layout to avoid PTY reflow.
	now := c.Now()
	if started.IsZero() {
		started = now
		a.openingPanes[id] = now
	}
	elapsed := now.Sub(started)
	if c.Instant() || elapsed >= paneEntrySettleTime {
		delete(a.openingPanes, id)
		return
	}
	scale := float32(0.9 + 0.1*workspacePaneAnimation.Spring.Progress(elapsed))
	box.Scale(scale, scale)
	c.AnimationFrame()
}

func (a *App) workspacePane(c *ui.Context, id string, colors theme.Palette, compact bool, workspace *ui.Rect) {
	if c.Preferences().ReduceMotion {
		c.DisableAnimations()
	}
	active := id == a.activePane()
	box := ui.Column(c.Key("pane-" + id)).Grow(1).FillWidth().Clip().Background(colors.Panel)
	tool, isTool := a.toolPanes[id]
	if isTool {
		label := "File manager pane"
		if tool.kind == toolMonitor {
			label = "System monitor pane"
		}
		box.Role(ui.RoleGroup).Label(a.T(label))
	} else if session, ok := a.session(id); ok {
		label := "Terminal pane %s"
		switch {
		case session.Kind == domain.SessionDatabase:
			label = "Database session %s"
		case session.Kind == domain.SessionProxmox:
			label = "Proxmox session %s"
		case session.Desktop != "":
			label = "Remote desktop %s"
		}
		box.Role(ui.RoleGroup).Label(a.T(label, session.TabTitle()))
	}
	motion := ui.ElementTransition{
		Position: true, Size: true, Animation: &workspacePaneAnimation,
		Match: workspacePaneMatch{id}, ScaleContent: true,
	}
	if c.Preferences().ReduceMotion || c.Instant() {
		motion.Animation, motion.Duration = nil, -1
	}
	box.Transition(motion)
	a.animatePaneEntry(c, box, id)
	if compact {
		// A constant border width avoids resizing PTYs when focus changes.
		border := ui.Transparent
		if active {
			border = c.Theme().Accent
		}
		border = box.AnimateColor("pane-focus", border, ui.Animation{Duration: 120 * time.Millisecond})
		box.Border(1, border)
	}
	box.Children(func() {
		switch {
		case !isTool:
			a.sessionPane(c, colors, id, active, compact, workspace)
		case tool.kind == toolFiles:
			a.fileManagerView(c, tool.owner, colors)
		case tool.kind == toolMonitor:
			a.monitorPanel(c, tool.owner, colors)
		}
	})
}

func (a *App) paneView(c *ui.Context, layout *paneLayout, size paneSize, colors theme.Palette, workspace *ui.Rect) {
	pane := layout.pane
	if pane.Leaf() {
		a.workspacePane(c, pane.SessionID, colors, true, workspace)
		return
	}
	if layout.first == nil {
		return
	}
	a.paneSplit(c, layout, size, colors, workspace)
}

// The split's containers deliberately do not clip. A matched terminal can move
// across the divider between parents without a flying copy of its live Draw
// callback. Only the terminal pane clips its own contents. ScaleContent keeps
// the grid at its destination size throughout a transition, avoiding repeated
// PTY resize messages and terminal reflow on every animation frame.
func (a *App) paneSplit(c *ui.Context, layout *paneLayout, size paneSize, colors theme.Palette, workspace *ui.Rect) {
	pane := layout.pane
	vertical := pane.Direction == domain.SplitHorizontal
	total := size.along(pane.Direction)
	divider := min(paneDividerSize, total)
	room := total - divider
	split := ui.Row(c.Key(paneSplitKey{pane})).Fill().AlignItems(ui.Stretch).MinWidth(0).MinHeight(0)
	if vertical {
		split.Column()
	}
	split.Children(func() {
		grip := ui.Box(c.Key("grip")).Absolute().ZIndex(2).Focusable().Role(ui.RoleSplitter).
			Label(a.T("Divider")).FocusRingOffset(-1).Step(10)
		back, forth := ui.KeyLeft, ui.KeyRight
		if vertical {
			grip.FillWidth().Height(6).Cursor(ui.CursorResizeNS).Orientation(ui.Horizontal)
			back, forth = ui.KeyUp, ui.KeyDown
		} else {
			grip.Width(6).FillHeight().Cursor(ui.CursorResizeEW).Orientation(ui.Vertical)
		}
		low, high, position := layout.divider(room)
		dx, dy, held := grip.Dragged()
		overshoot := ui.Local(grip, "overshoot", func() float32 { return 0 })
		want, changed := position, false
		if held {
			grip.Focus()
			c.DisableAnimations() // The divider follows the pointer immediately.
			delta := dx
			if vertical {
				delta = dy
			}
			if delta != 0 {
				want = position + delta + *overshoot
				changed = true
			}
		} else {
			*overshoot = 0
		}
		if grip.Shortcut(0, back) {
			want, changed = position-10, true
		}
		if grip.Shortcut(0, forth) {
			want, changed = position+10, true
		}
		if grip.DoubleClicked() {
			// Save an even split even if one side is currently clamped.
			if pane.Percent != 50 {
				pane.Percent = 50
				_, _, position = layout.divider(room)
				c.DisableAnimations()
				_ = a.persist()
			}
			grip.Focus()
		} else if changed && high > low {
			next := max(low, min(want, high))
			if held {
				*overshoot = want - next
			}
			if next != position {
				pane.Percent = next * 100 / room
				position = next
				c.DisableAnimations()
				_ = a.persist()
			}
		}
		grip.Range(float64(low), float64(high), float64(position))
		share := float32(.5)
		if room > 0 {
			share = position / room
		}
		child := func(key string, child *paneLayout, fraction, length float32) {
			e := ui.Box(c.Key(key)).Grow(fraction).Basis(0).MinWidth(0).MinHeight(0)
			if slices.Contains(domain.PaneSessions(child.pane), a.activePane()) {
				e.ZIndex(1)
			}
			e.Children(func() { a.paneView(c, child, size.withLength(pane.Direction, length), colors, workspace) })
		}
		child("first", layout.first, share, position)
		line := ui.Box(c.Key("line")).Shrink(0).Background(c.Theme().Border)
		if held || grip.Hovered() {
			line.Background(c.Theme().Accent)
		}
		if vertical {
			line.Height(divider).FillWidth()
		} else {
			line.Width(divider).FillHeight()
		}
		grip.AttachTo(line, ui.AnchorCenter, ui.AnchorCenter).AttachEdgeMargin(0)
		child("second", layout.second, 1-share, room-position)
	})
}

// Track the unanimated workspace size rather than any individual pane. When
// only the window grows or shrinks, predict the new size for this frame. The
// draw callback also catches changes to surrounding chrome, such as the sidebar.
func (a *App) measurePaneViewport(c *ui.Context, box ui.Element) paneSize {
	type observation struct {
		paneViewport
		window paneSize
	}
	observed := ui.Local(box, "pane-viewport", func() observation { return observation{} })
	w, h := c.Size()
	window := paneSize{w, h}
	size := window
	scale := float32(1)
	if observed.scale > 0 {
		size = paneSize{
			max(0, observed.size.width+(w-observed.window.width)),
			max(0, observed.size.height+(h-observed.window.height)),
		}
		scale = observed.scale
	}
	lastLayout := ui.Local(box, "pane-layout-size", func() paneSize { return size })
	if *lastLayout != size {
		// Insets and surrounding chrome resize the panes, just as the
		// window itself does. Only changes within the split tree animate.
		c.DisableAnimations()
		*lastLayout = size
	}
	a.paneViewport = paneViewport{size: size, scale: scale}
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		actual := paneViewport{size: paneSize{r.W, r.H}, scale: p.Scale()}
		*observed = observation{paneViewport: actual, window: window}
		if actual.size != size || actual.scale != scale {
			c.Invalidate()
		}
	})
	return size
}
