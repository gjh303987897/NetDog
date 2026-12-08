package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const trendDuration = 160 * time.Millisecond

type trendAxis struct {
	origin     int64
	start, end float32
	emphasis   float32
}

func (a trendAxis) x(bounds ui.Rect, stamp int64) float32 {
	return bounds.X + 2 + (float32(stamp-a.origin)-a.start)/max(1, a.end-a.start)*max(0, bounds.W-4)
}

// Interpolate the time window, keeping observed values and gaps intact.
func updateTrendAxis(c *ui.Context, chart ui.Element, first, last int64) trendAxis {
	type motion struct {
		origin, last int64
		start, end   valueMotion
		updated      time.Time
	}
	m := ui.Local(chart, "trend-axis", func() motion {
		return motion{origin: first, last: last, end: valueMotion{target: float32(last - first)}}
	})
	if m.last != last {
		if last > m.last && first <= m.last && motionEnabled(c) {
			m.updated = c.Now()
		} else {
			*m = motion{origin: first, end: valueMotion{target: float32(last - first)}}
		}
		m.last = last
	}
	axis := trendAxis{origin: m.origin}
	axis.start = m.start.update(c, float32(first-m.origin), trendDuration, !m.updated.IsZero())
	axis.end = m.end.update(c, float32(last-m.origin), trendDuration, !m.updated.IsZero())
	if elapsed := c.Now().Sub(m.updated); !m.updated.IsZero() && motionEnabled(c) && elapsed < 2*trendDuration {
		axis.emphasis = 1 - float32(elapsed)/float32(2*trendDuration)
		c.AnimationFrame()
	} else {
		m.updated = time.Time{}
	}
	return axis
}
