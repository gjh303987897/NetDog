package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const sessionTabSlide = 190 * time.Millisecond

type sessionTabSelection struct {
	id       string
	started  time.Time
	from, to ui.Rect
}

func (s *sessionTabSelection) position(now time.Time) ui.Rect {
	progress := ui.EaseOut(min(1, float32(now.Sub(s.started))/float32(sessionTabSlide)))
	mix := func(from, to float32) float32 { return from + (to-from)*progress }
	return ui.Rect{X: mix(s.from.X, s.to.X), Y: mix(s.from.Y, s.to.Y),
		W: mix(s.from.W, s.to.W), H: mix(s.from.H, s.to.H)}
}

func (s *sessionTabSelection) draw(c *ui.Context, row, tab ui.Element, id string, previous, viewport ui.Rect, glass, mac bool) {
	if id == "" {
		*s = sessionTabSelection{}
		return
	}
	origin, target := row.LayoutBounds(), tab.LayoutBounds()
	relative := func(box ui.Rect) ui.Rect {
		box.X -= origin.X
		box.Y -= origin.Y
		return box
	}
	visible := func(box ui.Rect) bool {
		return viewport.W > 0 && box.W > 0 && box.X < viewport.X+viewport.W && box.X+box.W > viewport.X
	}
	now := c.Now()
	if s.id != id {
		from := relative(previous)
		if !s.started.IsZero() {
			from = s.position(now)
		}
		s.started = time.Time{}
		// A distant keyboard selection can scroll the strip directly to
		// its destination. Only slide between tabs that share the viewport.
		if visible(previous) && visible(target) {
			s.from, s.started = from, now
		}
		s.id = id
	}
	s.to = relative(target)
	if !visible(target) || c.Instant() || c.Preferences().ReduceMotion || now.Sub(s.started) >= sessionTabSlide {
		s.started = time.Time{}
	}

	t := c.Theme()
	fill, border, radius := t.Surface, t.Border, float32(6)
	if mac && !glass {
		accent := t.Accent
		if !c.WindowActive() {
			accent = t.TextMuted
		}
		fill, border, radius = accent.Alpha(0.14), accent.Alpha(0.5), 7
		if tab.Pressed() {
			fill = accent.Alpha(0.23)
		}
		if c.Preferences().HighContrast {
			fill, border = t.Surface, t.Text
		}
	} else if glass {
		opacity := float32(0.09)
		if !c.WindowActive() {
			opacity = 0.045
		}
		if tab.Pressed() {
			opacity = 0.14
		}
		fill, border, radius = t.Text.Alpha(opacity), ui.Transparent, 13
		if mac {
			radius = 7
		}
		if c.Preferences().HighContrast {
			border = t.Border
		}
	}
	paint := func(p *ui.Painter, box ui.Rect) {
		p.Fill(box, fill, radius)
		if border.A > 0 {
			p.Stroke(box, border, radius, 1)
		}
	}
	if s.started.IsZero() {
		tab.Draw(paint)
		return
	}
	current := s.position(now)
	c.AnimationFrame()
	// Paint behind all tab contents, in the same clipped coordinate
	// space as the scrolled row. Buttons keep their original hit areas.
	row.Draw(func(p *ui.Painter, box ui.Rect) {
		marker := current
		marker.X += box.X
		marker.Y += box.Y
		paint(p, marker)
	})
}
