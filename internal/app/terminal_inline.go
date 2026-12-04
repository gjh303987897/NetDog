package app

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"netdog/internal/terminaloutput"
)

const maxDecoratedTerminalRows = 1024

type inlineOutputRow struct {
	raw, command    string
	directory       *inlineDirectoryRow
	directoryLabels *directoryLabels
	tone            terminaloutput.ReportTone
	percent         int // negative when there is no bar
	added, removed  float64
}

type inlineDecoration struct {
	id  any
	row inlineOutputRow
}

type inlineOutputRows struct {
	rows       map[any]inlineOutputRow
	order      []any
	progressID any
	progress   inlineOutputRow
}

func (r *inlineOutputRows) add(rows []inlineDecoration, progressID any, progress inlineOutputRow) {
	if len(rows) != 0 {
		if r.rows == nil {
			r.rows = make(map[any]inlineOutputRow)
		} else {
			r.rows = maps.Clone(r.rows)
		}
	}
	for _, decoration := range rows {
		if _, exists := r.rows[decoration.id]; !exists {
			r.order = append(r.order, decoration.id)
		}
		r.rows[decoration.id] = decoration.row
	}
	if extra := len(r.order) - maxDecoratedTerminalRows; extra > 0 {
		for _, key := range r.order[:extra] {
			delete(r.rows, key)
		}
		r.order = slices.Delete(r.order, 0, extra)
	}
	r.progressID, r.progress = progressID, progress
}

func inlineRows(rows []terminaloutput.ScreenRow, snapshot string, offsets []int, lens *terminaloutput.Lens) []inlineDecoration {
	start, end := terminaloutput.OutputRange(snapshot)
	if start >= end {
		return nil
	}
	if lens.Directory != nil && len(lens.Directory.Entries) > 0 {
		return inlineDirectoryRows(rows, offsets, start, end, lens.Directory)
	}
	var decorations []inlineDecoration
	for i, row := range rows {
		raw := strings.TrimRight(row.Text, " ")
		if offsets[i] < start || offsets[i] >= end || raw == "" || row.ID == nil {
			continue
		}
		format := inlineOutputRow{raw: raw, command: lens.Command, percent: -1}
		// Preserve the exact text and column boundaries of wrapped rows.
		if !row.Wrapped && (i == 0 || !rows[i-1].Wrapped) {
			if lens.Filesystems != nil {
				format.percent = filesystemRowPercent(raw, lens.Filesystems)
			}
			if lens.Report != nil {
				format.report(lens.Report)
			}
			if lens.Compose != nil {
				lower := strings.ToLower(raw)
				if strings.Contains(lower, "(unhealthy)") || strings.Contains(lower, "restarting (") {
					format.tone = terminaloutput.ReportWarning
				}
				if _, status, ok := strings.Cut(raw, "Exited ("); ok && !strings.HasPrefix(status, "0)") {
					format.tone = terminaloutput.ReportRemoved
				}
			}
		}
		decorations = append(decorations, inlineDecoration{row.ID, format})
	}
	return decorations
}

func (row *inlineOutputRow) report(report *terminaloutput.CommandReport) {
	for _, detail := range report.Rows {
		textMatch := detail.Text != "" && strings.HasSuffix(strings.TrimSpace(row.raw), detail.Text)
		labelMatch := detail.Label != "" && strings.HasPrefix(strings.TrimSpace(row.raw), detail.Label+":")
		if !textMatch && !labelMatch {
			continue
		}
		row.tone = detail.Tone
		switch visual := detail.Visual.(type) {
		case terminaloutput.UsageVisual:
			if visual.Compared {
				row.percent = int(visual.Fraction * 100)
			}
		case terminaloutput.MemoryVisual:
			if visual.Scaled {
				row.percent = int(visual.Fraction * 100)
			}
		case terminaloutput.DiffVisual:
			if visual.Scale > 0 {
				row.added = float64(visual.Added) / visual.Scale
				row.removed = float64(visual.Removed) / visual.Scale
			}
		case terminaloutput.ServiceVisual:
			if visual.Active == "failed" || visual.FileState == "bad" {
				row.tone = terminaloutput.ReportRemoved
			} else if visual.Active == "active" {
				row.tone = terminaloutput.ReportAdded
			}
		}
		return
	}
	if report.Summary != nil {
		if ping, ok := report.Summary.Visual.(*terminaloutput.PingVisual); ok && strings.Contains(row.raw, "packet loss") {
			row.percent = int((1 - ping.Loss) * 100)
			if ping.Loss > 0 {
				row.tone = terminaloutput.ReportWarning
			}
		}
	}
}

func filesystemRowPercent(raw string, fs *terminaloutput.FilesystemUsage) int {
	for _, entry := range fs.Entries {
		if !entry.HasPercent || entry.Mount != "" && !strings.HasSuffix(raw, entry.Mount) {
			continue
		}
		for _, field := range strings.Fields(raw) {
			if field == strconv.Itoa(entry.Percent)+"%" {
				return entry.Percent
			}
		}
	}
	return -1
}

func (a *App) terminalInlineLookup(id string) func(any) (inlineOutputRow, bool) {
	extra := a.terminalExtensions[id]
	if extra == nil || extra.rawOutput || a.Settings.TerminalOutputDisabled || len(extra.inline.rows) == 0 && extra.inline.progressID == nil {
		return nil
	}
	rows := extra.inline
	progressHidden := extra.FFmpegDismissed
	settings := a.Settings
	labels := newDirectoryLabels(a)
	return func(key any) (inlineOutputRow, bool) {
		row, found := rows.rows[key]
		if key == rows.progressID && !progressHidden {
			row, found = rows.progress, true
		}
		row.directoryLabels = &labels
		return row, found && settings.TerminalCommandOutputEnabled(row.command)
	}
}

func drawInlineOutput(p *ui.Painter, box ui.Rect, baseline float32, font ui.Font, fg, bg ui.Color, raw string, row inlineOutputRow) bool {
	if strings.TrimRight(raw, " ") != row.raw || box.H <= 0 || box.W <= 0 {
		return false
	}
	if row.directory != nil {
		return drawInlineDirectory(p, box, baseline, font, fg, bg, row.directory, row.directoryLabels)
	}
	theme := p.Theme()
	accent := theme.Accent
	switch {
	case row.tone == terminaloutput.ReportRemoved || row.command == "df" && row.percent >= 95:
		accent = theme.Danger
	case row.tone == terminaloutput.ReportWarning || row.command == "df" && row.percent >= 85:
		accent = theme.Warning
	case row.tone == terminaloutput.ReportAdded:
		accent = theme.Success
	}
	p.Clip(box, 0, func() {
		p.Fill(box, bg, 0)
		if bg.A > 0 {
			p.Fill(box, accent.Alpha(0.10), 0)
		}
		p.Glyphs(ui.Shape(row.raw, font), box.X, box.Y+baseline, fg)
		if row.percent >= 0 || row.added+row.removed > 0 {
			bar := ui.Rect{X: box.X, Y: box.Y + box.H - 3, W: box.W, H: 3}
			p.Fill(bar, fg.Alpha(0.18), 0)
			if row.percent >= 0 {
				bar.W *= float32(min(row.percent, 100)) / 100
				p.Fill(bar, accent, 0)
			} else {
				width := bar.W
				bar.W = width * float32(row.added)
				p.Fill(bar, theme.Success, 0)
				bar.X += bar.W
				bar.W = width * float32(row.removed)
				p.Fill(bar, theme.Danger, 0)
			}
		}
	})
	return true
}
