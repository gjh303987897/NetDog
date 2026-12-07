package app

import (
	"time"

	"github.com/egoist/mygo/ui"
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
	type state struct {
		key     K
		started time.Time
	}
	motion := ui.Local(element, "content-motion", func() state { return state{key: key} })
	if motion.key != key {
		motion.key, motion.started = key, c.Now()
	}
	elapsed := c.Now().Sub(motion.started)
	if !animate || !motionEnabled(c) || elapsed >= fileBodyDuration {
		motion.started = time.Time{}
	}
	if !motion.started.IsZero() {
		remaining := 1 - ui.EaseOut(float32(elapsed)/float32(fileBodyDuration))
		element.Translate(pose.X*remaining, pose.Y*remaining).Opacity(1 - pose.Fade*remaining)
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
	ui.Box(c).Size(12, 14).Shrink(0).Center().Role(ui.RoleNone).Children(func() {
		ui.Text(c, "▸").TextColor(c.Theme().TextMuted).Role(ui.RoleNone).Rotate(90 * progress)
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
