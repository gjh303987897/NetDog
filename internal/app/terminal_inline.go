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
	raw, name, detail, command string
	icon                       *ui.SVG
	tone                       terminaloutput.ReportTone
	percent                    int // negative when there is no bar
	added, removed             float64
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
	var decorations []inlineDecoration
	for i, row := range rows {
		raw := strings.TrimRight(row.Text, " ")
		if offsets[i] < start || offsets[i] >= end || raw == "" || row.ID == nil {
			continue
		}
		format := inlineOutputRow{raw: raw, command: lens.Command, percent: -1}
		// Preserve the exact text and column boundaries of wrapped rows.
		if !row.Wrapped && (i == 0 || !rows[i-1].Wrapped) {
			if lens.Directory != nil {
				format.directory(lens.Directory)
			}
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

func (row *inlineOutputRow) directory(directory *terminaloutput.DirectoryListing) {
	for _, file := range directory.Entries {
		if file.Heading != "" {
			if row.raw == file.Heading+":" {
				row.name, row.icon = row.raw, iconFolderClosed
				return
			}
			continue
		}
		detail, ok := strings.CutSuffix(row.raw, file.Name)
		if !ok || !strings.HasSuffix(detail, " ") || !strings.Contains(detail, file.Mode) {
			continue
		}
		row.name, row.detail, row.icon = file.Name, strings.TrimSpace(detail), iconFile
		switch file.Mode[0] {
		case 'd':
			row.icon = iconFolderClosed
		case 'l':
			row.icon = iconLink
		case 'b', 'c':
			row.icon = iconDrive
		}
		return
	}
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
	return func(key any) (inlineOutputRow, bool) {
		row, found := rows.rows[key]
		if key == rows.progressID && !progressHidden {
			row, found = rows.progress, true
		}
		return row, found && settings.TerminalCommandOutputEnabled(row.command)
	}
}

func drawInlineOutput(p *ui.Painter, box ui.Rect, baseline float32, font ui.Font, fg, bg ui.Color, raw string, row inlineOutputRow) bool {
	if strings.TrimRight(raw, " ") != row.raw || box.H <= 0 || box.W <= 0 {
		return false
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
		// Keep column widths and every glyph when the row does not have
		// room for an icon and the same filename and metadata separately.
		draw := func(text string, x float32, color ui.Color, font ui.Font) {
			p.Glyphs(ui.Shape(text, font), x, box.Y+baseline, color)
		}
		drawn := false
		if row.icon != nil {
			size := min(box.H-2, font.Size)
			nameFont := font
			nameFont.Weight = 700
			nameWidth, _ := p.MeasureText(0, ui.Span{Text: row.name, Font: font.Family, Size: font.Size, Weight: 700})
			detailWidth, _ := p.MeasureText(0, ui.Span{Text: row.detail, Font: font.Family, Size: font.Size})
			if size > 0 && nameWidth+detailWidth+size+18 <= box.W {
				p.Icon(row.icon, ui.Rect{X: box.X + 2, Y: box.Y + (box.H-size)/2, W: size, H: size}, accent)
				draw(row.name, box.X+size+6, fg, nameFont)
				draw(row.detail, box.X+size+nameWidth+16, fg.Alpha(0.78), font)
				drawn = true
			}
		}
		if !drawn {
			draw(row.raw, box.X, fg, font)
		}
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
