package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

const (
	disclosureDuration = 200 * time.Millisecond
	fileBodyDuration   = 150 * time.Millisecond
	editorDuration     = 160 * time.Millisecond
	cardDuration       = 120 * time.Millisecond
)

func motionEnabled(c *ui.Context) bool {
	return !c.Instant() && !c.Preferences().ReduceMotion
}

type valueMotion struct {
	from, target float32
	started      time.Time
}

func (m *valueMotion) value(now time.Time, duration time.Duration) float32 {
	if m.started.IsZero() {
		return m.target
	}
	progress := min(1, max(0, float32(now.Sub(m.started))/float32(duration)))
	return m.from + (m.target-m.from)*ui.EaseOut(progress)
}

func (m *valueMotion) update(c *ui.Context, target float32, duration time.Duration, animate bool) float32 {
	now := c.Now()
	if !animate || !motionEnabled(c) {
		*m = valueMotion{target: target}
	} else if m.target != target {
		m.from, m.target, m.started = m.value(now, duration), target, now
	}
	if !m.started.IsZero() {
		if now.Sub(m.started) >= duration {
			m.started = time.Time{}
		} else {
			c.AnimationFrame()
		}
	}
	return m.value(now, duration)
}

func motionFlag(on bool) float32 {
	if on {
		return 1
	}
	return 0
}

func contentMotion[K comparable](c *ui.Context, element ui.Element, key K, animate bool, pose ui.Pose) {
	contentMotionFor(c, element, key, animate, pose, fileBodyDuration)
}

func contentMotionFor[K comparable](c *ui.Context, element ui.Element, key K, animate bool, pose ui.Pose, duration time.Duration) {
	type state struct {
		key     K
		started time.Time
		pose    ui.Pose
	}
	motion := ui.Local(element, "content-motion", func() state { return state{key: key} })
	elapsed := c.Now().Sub(motion.started)
	if motion.key != key {
		if !motion.started.IsZero() && elapsed < duration {
			remaining := 1 - ui.EaseOut(float32(elapsed)/float32(duration))
			pose = ui.Pose{X: motion.pose.X * remaining, Y: motion.pose.Y * remaining, Fade: motion.pose.Fade * remaining}
		}
		motion.key, motion.started = key, c.Now()
		motion.pose, elapsed = pose, 0
	}
	if !animate || !motionEnabled(c) || elapsed >= duration {
		motion.started = time.Time{}
	}
	if !motion.started.IsZero() {
		remaining := 1 - ui.EaseOut(float32(elapsed)/float32(duration))
		element.Translate(motion.pose.X*remaining, motion.pose.Y*remaining).Opacity(1 - motion.pose.Fade*remaining)
		c.AnimationFrame()
	}
}

func fileManagerBody(c *ui.Context, pane *fileManagerPane, graphical bool, draw func()) {
	mode := "files"
	switch {
	case pane.previewOpen:
		mode = "preview"
	case pane.transfersOpen:
		mode = "transfers"
	}
	clip := ui.Box(c.Key("file-body")).Grow(1).FillWidth().MinWidth(0).MinHeight(0).Clip()
	clip.Children(func() {
		body := ui.Column(c.Key("file-body-content")).Fill().MinWidth(0).MinHeight(0)
		body.Children(draw)
		// A system PDF view and a live terminal manage their own drawing.
		contentMotion(c, body, mode, (mode != "files" || graphical) &&
			(mode != "preview" || pane.previewPDF == nil), ui.Pose{Y: 6, Fade: 0.20})
	})
}

func disclosureProgress(c *ui.Context, owner ui.Element, open, searching bool, duration time.Duration) float32 {
	type state struct {
		valueMotion
		searching bool
	}
	progress := ui.Local(owner, "disclosure", func() state {
		return state{valueMotion: valueMotion{target: motionFlag(open)}, searching: searching}
	})
	animate := !searching && !progress.searching
	progress.searching = searching
	return progress.update(c, motionFlag(open), duration, animate)
}

func disclosureArrow(c *ui.Context, progress float32) {
	color := c.Theme().TextMuted
	ui.Box(c).Size(14, 16).Shrink(0).Role(ui.RoleNone).Rotate(90 * progress).Draw(func(p *ui.Painter, r ui.Rect) {
		x, y := r.X+r.W/2, r.Y+r.H/2
		points := [][2]float32{{x - 2, y - 4}, {x + 2, y}, {x - 2, y + 4}}
		p.StrokePolyline(points, 1.6, color)
	})
}

// Keep the full contents laid out inside the clip so wrapping stays stable.
// Closing disables interaction as soon as the disclosure is toggled.
func disclosureBody(c *ui.Context, open bool, progress float32, draw func()) {
	if !motionEnabled(c) {
		progress = motionFlag(open)
	}
	if !open && progress <= 0 {
		return
	}
	clip := ui.Column(c).FillWidth().MinWidth(0).Shrink(0).IgnoreInput(!open).AccessHidden(!open)
	if progress < 1 {
		clip.ClipY()
	}
	var inner ui.Element
	clip.Children(func() {
		inner = ui.Column(c).FillWidth().MinWidth(0).Shrink(0)
		inner.Children(draw)
	})
	if progress < 1 {
		clip.Height(progress * inner.Bounds().H)
	}
}

func workspaceProgress(c *ui.Context, label string, fraction float64, duration time.Duration, smooth bool) {
	track := ui.Progress(c, fraction).Label(label).FillWidth()
	if fraction < 0 {
		return
	}
	target := float32(min(1, max(0, fraction)))
	motion := ui.Local(track, "progress-fill", func() valueMotion { return valueMotion{target: target} })
	value := motion.update(c, target, duration, smooth)
	if value != target {
		// Keep the native progress role and current value. Only the painted
		// fill interpolates during the transition.
		t := c.Theme()
		track.Draw(func(p *ui.Painter, r ui.Rect) {
			radius := r.H / 2
			p.Fill(r, t.Border, radius)
			r.W *= value
			p.Fill(r, t.Accent, radius)
		})
	}
}

const editorHighlightDuration = 420 * time.Millisecond

type editorReturnMotion struct {
	id        string
	requested time.Time
}

func (a *App) connectionListScroll(key string) *ui.ScrollState {
	if a.connectionScroll == nil {
		a.connectionScroll = make(map[string]*ui.ScrollState)
	}
	if a.connectionScroll[key] == nil {
		a.connectionScroll[key] = &ui.ScrollState{}
	}
	return a.connectionScroll[key]
}

func (a *App) revealEditedConnection(id string) {
	a.editorReturn = editorReturnMotion{id: id, requested: time.Now()}
}

func (a *App) highlightEditedConnection(c *ui.Context, card ui.Element, id string) {
	if id == "" {
		return
	}
	started := ui.Local(card, "editor-return", func() time.Time { return time.Time{} })
	if a.editorReturn.id == id && time.Since(a.editorReturn.requested) <= time.Second {
		a.editorReturn = editorReturnMotion{}
		card.ScrollIntoView()
		*started = c.Now()
	}
	elapsed := c.Now().Sub(*started)
	if started.IsZero() || !motionEnabled(c) || elapsed >= editorHighlightDuration {
		*started = time.Time{}
		return
	}
	t := c.Theme()
	opacity := 1 - ui.EaseOut(float32(elapsed)/float32(editorHighlightDuration))
	card.DrawOver(func(p *ui.Painter, r ui.Rect) {
		p.Stroke(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: max(0, r.W-2), H: max(0, r.H-2)},
			t.Accent.Alpha(opacity*0.75), 8, 2)
	})
	c.AnimationFrame()
}

const groupMoveRevealDuration = 1200 * time.Millisecond

type groupMoveFeedback struct {
	group    string
	members  map[domain.ConnectionRef]bool
	started  time.Time
	scrolled bool
}

func (a *App) showGroupMove(target string, members map[domain.ConnectionRef]bool, now time.Time) {
	if len(members) > 0 {
		a.groupMove = groupMoveFeedback{group: domain.ConnectionGroupKey(target), members: members, started: now}
	}
}

func (a *App) highlightGroupMove(c *ui.Context, card ui.Element, ref domain.ConnectionRef) {
	move := &a.groupMove
	if !move.members[ref] || c.Now().Sub(move.started) >= editorHighlightDuration {
		return
	}
	seen := ui.Local(card, "group-move", func() time.Time { return time.Time{} })
	if *seen != move.started {
		*seen = move.started
		if !move.scrolled {
			move.scrolled = true
			card.ScrollIntoView()
		}
	}
	if !motionEnabled(c) {
		return
	}
	ink := c.Theme().Accent.Alpha(0.8 * (1 - ui.EaseOut(float32(c.Now().Sub(move.started))/float32(editorHighlightDuration))))
	card.DrawOver(func(p *ui.Painter, r ui.Rect) {
		p.Stroke(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: max(0, r.W-2), H: max(0, r.H-2)}, ink, 8, 2)
	})
	c.AnimationFrame()
}

const confirmationDuration = 140 * time.Millisecond

func confirmationIntro(c *ui.Context, panel ui.Element) {
	introPose(c, panel, ui.Pose{Y: 6, Fade: .22}, confirmationDuration)
}
