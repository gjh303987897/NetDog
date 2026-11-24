package filemanager

import (
	"io"
	"sync/atomic"
)

// PreviewProgress tracks one loading preview independently of its contents.
type PreviewProgress struct {
	state    atomic.Pointer[PreviewProgressSnapshot]
	onChange func()
}

type PreviewProgressSnapshot struct {
	Read, Total int64
	Rendering   bool
}

func NewPreviewProgress(onChange func()) *PreviewProgress {
	return &PreviewProgress{onChange: onChange}
}

func (p *PreviewProgress) Snapshot() PreviewProgressSnapshot {
	if p != nil {
		if state := p.state.Load(); state != nil {
			return *state
		}
	}
	return PreviewProgressSnapshot{}
}

func (p *PreviewProgress) publish(state PreviewProgressSnapshot) {
	p.state.Store(&state)
	if p.onChange != nil {
		p.onChange()
	}
}

func (p *PreviewProgress) trackRead(total int64) io.Writer {
	if p == nil || total <= 0 {
		return nil
	}
	p.publish(PreviewProgressSnapshot{Total: total})
	return &previewReadCounter{progress: p, total: total, lastPercent: -1}
}

func (p *PreviewProgress) renderPDF() {
	if p != nil {
		p.publish(PreviewProgressSnapshot{Rendering: true})
	}
}

type previewReadCounter struct {
	progress                 *PreviewProgress
	read, total, lastPercent int64
}

func (w *previewReadCounter) Write(chunk []byte) (int, error) {
	w.read = min(w.read+int64(len(chunk)), w.total)
	// Redraw on the first bytes and on whole percentage changes.
	if percent := w.read * 100 / w.total; percent > w.lastPercent {
		w.lastPercent = percent
		w.progress.publish(PreviewProgressSnapshot{Read: w.read, Total: w.total})
	}
	return len(chunk), nil
}
