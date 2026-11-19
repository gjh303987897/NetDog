package app

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	"netcatty/internal/theme"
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

func (a *App) workspacePane(c *ui.Context, id string, colors theme.Palette, compact bool) {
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
		box.Role(ui.RoleGroup).Label(a.T("Terminal pane %s", session.Title))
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
			a.sessionTerminal(c, colors, id, active, compact)
		case tool.kind == toolFiles:
			a.fileManagerView(c, tool.owner, colors)
		case tool.kind == toolMonitor:
			a.monitorPanel(c, tool.owner, colors)
		}
	})
}

func (a *App) paneView(c *ui.Context, pane *domain.Pane, colors theme.Palette) {
	if pane == nil {
		return
	}
	if pane.Leaf() {
		a.workspacePane(c, pane.SessionID, colors, true)
		return
	}
	if len(pane.Children) != 2 {
		return
	}
	a.paneSplit(c, pane, colors)
}

// The split's containers deliberately do not clip. A matched terminal can move
// across the divider between parents without a flying copy of its live Draw
// callback. Only the terminal pane clips its own contents. ScaleContent keeps
// the grid at its destination size throughout a transition, avoiding repeated
// PTY resize messages and terminal reflow on every animation frame.
func (a *App) paneSplit(c *ui.Context, pane *domain.Pane, colors theme.Palette) {
	vertical := pane.Direction == domain.SplitHorizontal
	split := ui.Row(c.Key(paneSplitKey{pane})).Fill().AlignItems(ui.Stretch).MinWidth(0).MinHeight(0)
	if vertical {
		split.Column()
	}
	split.Children(func() {
		grip := ui.Box(c.Key("grip")).Absolute().ZIndex(2).Focusable().Role(ui.RoleSplitter).
			Label(a.T("Divider")).FocusRingOffset(-1).Step(10)
		back, forth := ui.KeyLeft, ui.KeyRight
		total := split.LayoutBounds().W
		if vertical {
			grip.FillWidth().Height(6).Cursor(ui.CursorResizeNS).Orientation(ui.Horizontal)
			back, forth, total = ui.KeyUp, ui.KeyDown, split.LayoutBounds().H
		} else {
			grip.Width(6).FillHeight().Cursor(ui.CursorResizeEW).Orientation(ui.Vertical)
		}
		room := max(total-1, 0)
		minPane := float32(40)
		low, high := min(minPane, room/2), max(room-minPane, room/2)
		position := max(low, min(pane.Percent*room/100, high))
		grip.Range(float64(low), float64(high), float64(position))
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
			want, changed = room/2, true
			grip.Focus()
		}
		if changed && room > 0 {
			fit := max(low, min(want, high))
			if held {
				*overshoot = want - fit
			}
			percent := fit * 100 / room
			if percent != pane.Percent {
				pane.Percent = percent
				c.DisableAnimations()
				_ = a.persist()
			}
		}
		share := max(0, min(pane.Percent, 100)) / 100
		first := ui.Box(c.Key("first")).Grow(share).Shrink(1).MinWidth(0).MinHeight(0)
		configureChild := func(e ui.Element, child *domain.Pane) {
			if vertical {
				e.MinHeight(minPane)
			} else {
				e.MinWidth(minPane)
			}
			if slices.Contains(domain.PaneSessions(child), a.activePane()) {
				e.ZIndex(1)
			}
		}
		configureChild(first, pane.Children[0])
		first.Children(func() { a.paneView(c, pane.Children[0], colors) })
		line := ui.Box(c.Key("line")).Shrink(0).Background(c.Theme().Border)
		if held || grip.Hovered() {
			line.Background(c.Theme().Accent)
		}
		if vertical {
			line.Height(1).FillWidth()
		} else {
			line.Width(1).FillHeight()
		}
		grip.AttachTo(line, ui.AnchorCenter, ui.AnchorCenter).AttachEdgeMargin(0)
		second := ui.Box(c.Key("second")).Grow(1 - share).Shrink(1).MinWidth(0).MinHeight(0)
		configureChild(second, pane.Children[1])
		second.Children(func() { a.paneView(c, pane.Children[1], colors) })
	})
}
