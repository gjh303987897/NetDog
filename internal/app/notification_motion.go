package app

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	notificationFallDuration = 640 * time.Millisecond
	maxNotificationExits     = 3
)

type notificationExit struct {
	toast   ui.Toast
	bounds  ui.Rect
	started time.Time
	shards  []notificationShard
}

type notificationMotionState struct {
	shown []ui.Toast
	exits []notificationExit
}

func (a *App) notificationExits(c *ui.Context, shown []ui.Toast, width, height, controlSize float32, motion bool) {
	state := ui.Local(c.Root(), "netdog.notification.motion", func() notificationMotionState { return notificationMotionState{} })
	now := c.Now()
	if !motion {
		state.exits = nil
	} else {
		state.exits = slices.DeleteFunc(state.exits, func(exit notificationExit) bool {
			return now.Sub(exit.started) >= notificationFallDuration
		})
		for _, toast := range state.shown {
			life := toast.Data.(*notificationLife)
			if !life.closed {
				continue
			}
			// If the window resumes after the deadline and the whole fall,
			// there is nothing left to paint.
			started := now
			if life.deadline.Before(started) {
				started = life.deadline
			}
			bounds := life.handle.Bounds(c)
			if now.Sub(started) >= notificationFallDuration || bounds.W <= 0 || bounds.H <= 0 ||
				bounds.X >= width || bounds.Y >= height {
				continue
			}
			state.exits = append(state.exits, notificationExit{
				toast: toast, bounds: bounds, started: started, shards: notificationShards(bounds),
			})
		}
		if excess := len(state.exits) - maxNotificationExits; excess > 0 {
			state.exits = slices.Delete(state.exits, 0, excess)
		}
	}
	state.shown = slices.Delete(state.shown, 0, len(state.shown))
	for _, toast := range shown {
		if life, ok := toast.Data.(*notificationLife); ok && !life.closed {
			state.shown = append(state.shown, toast)
		}
	}
	if len(state.exits) == 0 {
		return
	}
	ui.Overlay(c, func() {
		for _, exit := range state.exits {
			box := exit.bounds
			c.After(exit.started.Add(notificationFallDuration).Sub(now))
			key := struct {
				id string
				at time.Time
			}{exit.toast.ID, exit.started}
			card := ui.Box(c).Key(key).Absolute().Left(box.X).Top(box.Y).Size(box.W, box.H).
				IgnoreInput(true).AccessHidden(true).Effect(notificationFall{
				shards: exit.shards, started: exit.started, distance: max(0, height-box.Y),
			})
			a.notificationCard(c, card, exit.toast, controlSize, nil, nil)
		}
	})
}

type notificationShard struct {
	clip               ui.Path
	center             ui.Point
	drift, spin, delay float32
	reach              float32
}

// Triangulate a staggered grid so the cracks follow irregular edges and each
// shard carries its part of the card's text, icons, and border.
func notificationShards(box ui.Rect) []notificationShard {
	const cols, rows = 5, 2
	var grid [rows + 1][cols + 1]ui.Point
	for y := range grid {
		for x := range grid[y] {
			px, py := float32(x), float32(y)
			if x > 0 && x < cols {
				px += float32((x*17+y*13)%7-3) * 0.11
			}
			if y > 0 && y < rows {
				py += float32((x*13+y*11)%7-3) * 0.12
			}
			grid[y][x] = ui.Point{X: box.X + px*box.W/cols, Y: box.Y + py*box.H/rows}
		}
	}
	shards := make([]notificationShard, 0, cols*rows*2)
	add := func(a, b, c ui.Point) {
		i := len(shards)
		center := ui.Point{X: (a.X + b.X + c.X) / 3, Y: (a.Y + b.Y + c.Y) / 3}
		// A bound on the shard's radius leaves room for its full rotation
		// to clear the bottom edge before the effect is removed.
		reach := max(a.X, b.X, c.X) - min(a.X, b.X, c.X) + max(a.Y, b.Y, c.Y) - min(a.Y, b.Y, c.Y)
		shard := notificationShard{
			center: center, reach: reach,
			drift: float32((i*17+5)%23-13) * 5,
			spin:  float32((i*19+7)%23-11) * 13,
			delay: float32((i*13)%11) * 0.008,
		}
		shard.clip.MoveTo(a.X, a.Y).LineTo(b.X, b.Y).LineTo(c.X, c.Y).Close()
		shards = append(shards, shard)
	}
	for y := range rows {
		for x := range cols {
			a, b, c, d := grid[y][x], grid[y][x+1], grid[y+1][x+1], grid[y+1][x]
			if (x+y)%2 == 0 {
				add(a, b, c)
				add(a, c, d)
			} else {
				add(a, b, d)
				add(b, c, d)
			}
		}
	}
	return shards
}

type notificationFall struct {
	shards   []notificationShard
	started  time.Time
	distance float32
}

func (notificationFall) EffectMargin() ui.Point { return ui.Point{} }

func (f notificationFall) PaintEffect(p *ui.Painter, box ui.Rect, bitmap *ui.Bitmap, inset ui.Point) {
	elapsed := p.Now().Sub(f.started)
	if elapsed >= notificationFallDuration {
		return
	}
	p.AnimationFrame()
	progress := float32(elapsed) / float32(notificationFallDuration)
	scale := p.Scale()
	src := ui.Rect{X: inset.X, Y: inset.Y, W: box.W * scale, H: box.H * scale}
	draw := func() { p.ImageRegion(bitmap, src, box, ui.ImageOptions{}) }
	if progress <= 0 {
		draw()
		return
	}
	for _, shard := range f.shards {
		t := max(0, (progress-shard.delay)/(1-shard.delay))
		dx := shard.drift * t
		dy := (f.distance + shard.reach + 12) * t * t
		if dy-shard.reach >= f.distance {
			continue
		}
		transform := ui.Rotation(shard.spin * t).Then(ui.Translation(dx, dy))
		p.Transform(transform, shard.center.X, shard.center.Y, func() {
			p.ClipPath(&shard.clip, draw)
		})
	}
}
