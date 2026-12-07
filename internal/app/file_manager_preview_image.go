package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/filemanager"
)

const (
	filePreviewImageZoomStep = 1.25
	filePreviewImageMaxZoom  = 8
	filePreviewZoomDuration  = 160 * time.Millisecond
)

type filePreviewImageState struct {
	zoom      float32
	pan       ui.Point // Offset from the center as a fraction of the image size.
	last      ui.Point
	pressed   bool
	dragging  bool
	animation previewZoom
}

type previewZoom struct {
	started         time.Time
	fromZoom        float32
	fromPan, anchor ui.Point
}

func (s filePreviewImageState) display(now time.Time, width, height float32, bitmap *ui.Bitmap) filePreviewImageState {
	motion := s.animation
	if motion.started.IsZero() || now.Sub(motion.started) >= filePreviewZoomDuration {
		return s
	}
	p := ui.EaseOut(max(0, float32(now.Sub(motion.started))/float32(filePreviewZoomDuration)))
	zoom := motion.fromZoom + (s.zoom-motion.fromZoom)*p
	from := s
	from.zoom, from.pan = motion.fromZoom, motion.fromPan
	from.zoomAt(width, height, bitmap, zoom, motion.anchor)
	return from
}

func (s *filePreviewImageState) animateZoom(c *ui.Context, width, height float32, bitmap *ui.Bitmap, zoom float32, anchor ui.Point) {
	from := s.display(c.Now(), width, height, bitmap)
	if motionEnabled(c) {
		s.zoom, s.pan = from.zoom, from.pan
	}
	s.zoomAt(width, height, bitmap, zoom, anchor)
	s.animation = previewZoom{}
	if motionEnabled(c) && s.zoom != from.zoom {
		s.animation = previewZoom{started: c.Now(), fromZoom: from.zoom, fromPan: from.pan, anchor: anchor}
	}
}

func (a *App) filePreviewImageControls(c *ui.Context, pane *filePreviewPanel) {
	ui.Row(c.Key("file-preview-image-controls")).Gap(6).AlignItems(ui.Center).Children(func() {
		button := func(text, label string, disabled bool) bool {
			control := ui.Button(c, text).Label(label).Tooltip(label).Disabled(disabled)
			if a.mobile != nil {
				control.MinWidth(44).MinHeight(44)
			}
			return control.Clicked()
		}
		state := &pane.imageState
		zoom := state.zoom
		if button("−", a.T("Zoom out"), state.zoom <= 1) {
			zoom /= filePreviewImageZoomStep
		}
		fit := a.T("Fit to window")
		if button(fit, fit, state.zoom <= 1) {
			zoom = 1
		}
		if button("+", a.T("Zoom in"), state.zoom >= filePreviewImageMaxZoom) {
			zoom *= filePreviewImageZoomStep
		}
		if zoom != state.zoom {
			viewport := pane.imageViewport.Bounds(c)
			state.animateZoom(c, viewport.W, viewport.H, pane.previewBitmap, zoom, ui.Point{X: viewport.W / 2, Y: viewport.H / 2})
		}
	})
}

func (a *App) filePreviewImageView(c *ui.Context, pane *filePreviewPanel, preview *filemanager.Preview) {
	if !motionEnabled(c) || c.Now().Sub(pane.imageState.animation.started) >= filePreviewZoomDuration {
		pane.imageState.animation = previewZoom{}
	}
	// Painting uses a snapshot of the interaction state and the current layout.
	state, bitmap := pane.imageState, pane.previewBitmap
	ui.Box(c).Grow(1).FillWidth().MinWidth(0).MinHeight(0).Padding(12).Children(func() {
		view := ui.Box(c.Key("file-preview-image-" + preview.Path)).Fill().MinWidth(0).MinHeight(0).
			Bind(&pane.imageViewport).Label(a.T("Image preview of %s", preview.Name)).Role(ui.RoleImage)
		if state.zoom > 1 {
			cursor := ui.CursorGrab
			if state.dragging {
				cursor = ui.CursorGrabbing
			}
			view.Cursor(cursor)
		}
		view.Draw(func(p *ui.Painter, viewport ui.Rect) {
			if !state.animation.started.IsZero() && p.Now().Sub(state.animation.started) < filePreviewZoomDuration {
				p.AnimationFrame()
			}
			image := state.display(p.Now(), viewport.W, viewport.H, bitmap).imageBounds(viewport, bitmap)
			p.Clip(viewport, 0, func() { p.Image(bitmap, image, ui.FillBox) })
		}).HandleInput(func(event ui.InputEvent) bool {
			unlock := a.lockStateIfNeeded()
			defer unlock()
			if pane.preview != preview {
				return false
			}
			viewport := pane.imageViewport.Bounds(c)
			return pane.imageState.handleInput(c, viewport.W, viewport.H, bitmap, event)
		})
	})
}

func (s filePreviewImageState) imageBounds(viewport ui.Rect, bitmap *ui.Bitmap) ui.Rect {
	w, h := bitmap.Size()
	fit := min(viewport.W/float32(w), viewport.H/float32(h)) * s.zoom
	width, height := float32(w)*fit, float32(h)*fit
	return ui.Rect{
		X: viewport.X + (viewport.W-width)/2 + clampPreviewImagePan(s.pan.X*width, width, viewport.W),
		Y: viewport.Y + (viewport.H-height)/2 + clampPreviewImagePan(s.pan.Y*height, height, viewport.H),
		W: width, H: height,
	}
}

func clampPreviewImagePan(offset, imageSize, viewportSize float32) float32 {
	room := max(0, (imageSize-viewportSize)/2)
	return min(max(offset, -room), room)
}

func (s *filePreviewImageState) place(viewWidth, viewHeight float32, image ui.Rect) {
	s.pan.X = clampPreviewImagePan(image.X+(image.W-viewWidth)/2, image.W, viewWidth) / image.W
	s.pan.Y = clampPreviewImagePan(image.Y+(image.H-viewHeight)/2, image.H, viewHeight) / image.H
}

func (s *filePreviewImageState) zoomAt(width, height float32, bitmap *ui.Bitmap, zoom float32, anchor ui.Point) {
	zoom = min(max(zoom, 1), filePreviewImageMaxZoom)
	if zoom == 1 {
		s.zoom, s.pan = 1, ui.Point{}
		return
	}
	if zoom == s.zoom || width <= 0 || height <= 0 {
		return
	}
	// Keep the same point under the pointer where the image edges allow it.
	image := s.imageBounds(ui.Rect{W: width, H: height}, bitmap)
	ratio := zoom / s.zoom
	image.X = anchor.X + (image.X-anchor.X)*ratio
	image.Y = anchor.Y + (image.Y-anchor.Y)*ratio
	image.W *= ratio
	image.H *= ratio
	s.zoom = zoom
	s.place(width, height, image)
}

func (s *filePreviewImageState) handleInput(c *ui.Context, width, height float32, bitmap *ui.Bitmap, event ui.InputEvent) bool {
	point := ui.Point{X: event.X, Y: event.Y}
	takeControl := func() {
		if motionEnabled(c) {
			*s = s.display(c.Now(), width, height, bitmap)
		}
		s.animation = previewZoom{}
	}
	switch event.Kind {
	case ui.InputScroll:
		if event.DY == 0 || math.Abs(float64(event.DX)) > math.Abs(float64(event.DY)) {
			return false
		}
		if !event.Momentum {
			takeControl()
			steps := float64(-event.DY) / 48
			if !event.Precise {
				steps = math.Copysign(1, steps)
			}
			factor := float32(math.Pow(filePreviewImageZoomStep, steps))
			s.zoomAt(width, height, bitmap, s.zoom*factor, point)
		}
	case ui.InputZoom:
		takeControl()
		s.zoomAt(width, height, bitmap, s.zoom*event.Scale, point)
	case ui.InputPointerDown:
		if event.Button != 0 {
			return false
		}
		s.last, s.pressed, s.dragging = point, true, false
	case ui.InputPointerMove:
		if !s.pressed {
			return false
		}
		dx, dy := point.X-s.last.X, point.Y-s.last.Y
		if !s.dragging && dx*dx+dy*dy < 16 {
			return true
		}
		takeControl()
		s.last, s.dragging = point, true
		if s.zoom > 1 && width > 0 && height > 0 {
			image := s.imageBounds(ui.Rect{W: width, H: height}, bitmap)
			image.X += dx
			image.Y += dy
			s.place(width, height, image)
		}
	case ui.InputPointerUp:
		if event.Button != 0 || !s.pressed {
			return false
		}
		if event.Clicks == 2 && !s.dragging && !event.Canceled &&
			(ui.Rect{W: width, H: height}).Contains(point.X, point.Y) {
			zoom := float32(2)
			if s.zoom > 1 {
				zoom = 1
			}
			s.animateZoom(c, width, height, bitmap, zoom, point)
		}
		s.pressed, s.dragging = false, false
	default:
		return false
	}
	return true
}
