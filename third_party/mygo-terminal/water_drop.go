package terminal

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	waterDropHold     = 1500 * time.Millisecond
	waterDropDuration = 760 * time.Millisecond
)

// The decoration follows the terminal's local selection press and never takes input.
type waterDrop struct {
	originX, originY  float32
	deadline, started time.Time
}

func (w *waterDrop) active() bool {
	return !w.deadline.IsZero() || !w.started.IsZero()
}

func (w *waterDrop) arm(ev ui.InputEvent) {
	*w = waterDrop{originX: ev.X, originY: ev.Y, deadline: ev.Time.Add(waterDropHold)}
}

func (w *waterDrop) pointer(ev ui.InputEvent, size [2]float32) {
	if ev.Canceled {
		*w = waterDrop{}
		return
	}
	switch ev.Kind {
	case ui.InputPointerDown, ui.InputPointerUp:
		w.deadline = time.Time{}
	case ui.InputPointerMove:
		dx, dy := ev.X-w.originX, ev.Y-w.originY
		if dx*dx+dy*dy > 25 || ev.X < 0 || ev.Y < 0 || ev.X >= size[0] || ev.Y >= size[1] {
			w.deadline = time.Time{}
		}
	}
}

func (w *waterDrop) frame(c *ui.Context, focused bool) {
	if !w.active() {
		return
	}
	if !focused || !c.WindowActive() || c.Preferences().ReduceMotion || c.Instant() {
		*w = waterDrop{}
		return
	}
	now := c.Now()
	if !w.deadline.IsZero() {
		if now.Before(w.deadline) {
			c.After(w.deadline.Sub(now))
			return
		}
		w.started, w.deadline = now, time.Time{}
	}
	if now.Sub(w.started) >= waterDropDuration {
		*w = waterDrop{}
		return
	}
	c.AnimationFrame()
}

func (w *waterDrop) paint(p *ui.Painter, pane ui.Rect, now time.Time) {
	if w.started.IsZero() {
		return
	}
	p.Clip(pane, 0, func() {
		w.paintWater(p, pane.X+w.originX, pane.Y+w.originY, now.Sub(w.started))
	})
}

func (w *waterDrop) paintWater(p *ui.Painter, x, y float32, elapsed time.Duration) {
	water, glint := ui.Hex("#2b78be"), ui.Hex("#eefaff")
	if p.Theme().Dark {
		water, glint = ui.Hex("#329dde"), ui.Hex("#c5f4ff")
	}
	const fall = 100 * time.Millisecond
	if elapsed < fall {
		t := float32(elapsed) / float32(fall)
		y -= 28 * (1 - t*t)
		waterGlow(p, x, y, 5, glint.Alpha(0.95), water.Alpha(0.85))
		return
	}
	impact := elapsed - fall
	if t := float32(impact) / float32(230*time.Millisecond); t < 1 {
		waterGlow(p, x, y, 8+25*ui.EaseOut(t), glint.Alpha(0.8*(1-t)), water.Alpha(0.36*(1-t)))
	}
	for i := range 3 {
		t := float32(impact-time.Duration(i)*70*time.Millisecond) / float32(520*time.Millisecond)
		if t < 0 || t >= 1 {
			continue
		}
		radius := 8 + (112-12*float32(i))*ui.EaseOut(t)
		alpha := (1 - t) * (0.85 - 0.16*float32(i))
		// The blue trough and narrow bright crest travel together.
		p.FillRadialGradient(waterCircle(x, y, radius), ui.RadialGradient{
			Radius: radius,
			Stops: []ui.GradientStop{
				{Color: ui.Transparent, At: 1 - 6/radius},
				{Color: water.Alpha(alpha), At: 1 - 3.5/radius},
				{Color: glint.Alpha(alpha), At: 1 - 1.6/radius},
				{Color: ui.Transparent, At: 1},
			},
		}, radius)
	}
}

func waterGlow(p *ui.Painter, x, y, radius float32, center, edge ui.Color) {
	p.FillRadialGradient(waterCircle(x, y, radius), ui.RadialGradient{
		Radius: radius,
		Stops:  []ui.GradientStop{{Color: center, At: 0}, {Color: edge, At: 0.45}, {Color: ui.Transparent, At: 1}},
	}, radius)
}

func waterCircle(x, y, radius float32) ui.Rect {
	return ui.Rect{X: x - radius, Y: y - radius, W: 2 * radius, H: 2 * radius}
}
