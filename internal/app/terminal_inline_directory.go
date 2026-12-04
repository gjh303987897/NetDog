package app

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/egoist/mygo/ui"

	"netdog/internal/terminaloutput"
)

const (
	directoryName = iota
	directoryMode
	directoryLinks
	directoryOwner
	directoryGroup
	directorySize
	directoryModified
	directoryInode
	directoryBlocks
	directoryColumnCount
)

type directoryLabels struct {
	text  [directoryColumnCount]string
	width [directoryColumnCount]int
}

func newDirectoryLabels(a *App) directoryLabels {
	var labels directoryLabels
	for col, key := range [...]string{"Name", "Permissions", "Hard links", "File owner", "File group", "Size", "Modified", "Inode", "Blocks"} {
		labels.text[col] = a.T(key)
		labels.width[col] = ansi.StringWidth(labels.text[col])
	}
	return labels
}

type inlineDirectoryTable struct {
	width [directoryColumnCount]int
}

type inlineDirectoryRow struct {
	table       *inlineDirectoryTable
	entry       *terminaloutput.DirectoryEntry // nil on a column header
	part, parts int                            // physical rows of this logical line
	alternate   bool
}

func directoryFields(entry *terminaloutput.DirectoryEntry) [directoryColumnCount]string {
	return [directoryColumnCount]string{
		entry.Name, entry.Mode, entry.Links, entry.Owner, entry.Group,
		entry.Size, entry.Modified, entry.Inode, entry.Blocks,
	}
}

func inlineDirectoryRows(rows []terminaloutput.ScreenRow, offsets []int, start, end int, listing *terminaloutput.DirectoryListing) []inlineDecoration {
	table := &inlineDirectoryTable{}
	entries := make(map[int]*terminaloutput.DirectoryEntry, len(listing.Entries))
	for i := range listing.Entries {
		entry := &listing.Entries[i]
		entries[entry.Line] = entry
		for col, field := range directoryFields(entry) {
			if col != directoryName {
				table.width[col] = max(table.width[col], ansi.StringWidth(field))
			}
		}
	}
	var decorations []inlineDecoration
	line, stripe, total := 0, false, 0
	for i := 0; i < len(rows) && offsets[i] < end; {
		next := i + 1
		for next < len(rows) && rows[next-1].Wrapped {
			next++
		}
		if offsets[i] < start {
			i = next
			continue
		}
		header := total < len(listing.Totals) && listing.Totals[total] == line
		if header {
			total++
			stripe = false
		}
		entry := entries[line]
		if (header || entry != nil) && offsets[next-1] < end && !rows[next-1].Wrapped {
			complete := true
			for _, row := range rows[i:next] {
				if row.ID == nil {
					complete = false
				}
			}
			if complete {
				for k := i; k < next; k++ {
					format := &inlineDirectoryRow{table, entry, k - i, next - i, stripe}
					decorations = append(decorations, inlineDecoration{rows[k].ID, inlineOutputRow{
						raw: strings.TrimRight(rows[k].Text, " "), command: "ls", directory: format, percent: -1,
					}})
				}
			}
		}
		if entry != nil && entry.Heading == "" {
			stripe = !stripe
		}
		i, line = next, line+1
	}
	return decorations
}

const directoryColumnGap = 2

func (table *inlineDirectoryTable) columns(available int, labels *directoryLabels) [directoryColumnCount]int {
	widths := table.width
	reserved := 0
	for col := directoryMode; col < directoryColumnCount; col++ {
		if widths[col] > 0 {
			widths[col] = max(widths[col], labels.width[col])
			reserved += widths[col] + directoryColumnGap
		}
	}
	// Keep the name readable before showing metadata. Wide panes show every
	// field and compact panes give priority to size and permissions.
	for _, col := range [...]int{directoryBlocks, directoryInode, directoryLinks, directoryGroup, directoryOwner, directoryModified, directoryMode, directorySize} {
		if reserved+16 <= available {
			break
		}
		if widths[col] > 0 {
			reserved -= widths[col] + directoryColumnGap
			widths[col] = 0
		}
	}
	widths[directoryName] = available - reserved
	return widths
}

func directoryNamePart(name string, width, part, parts int) string {
	for i := 0; i <= part && name != ""; i++ {
		if i == parts-1 {
			return ansi.Truncate(name, width, "…")
		}
		line := ansi.Truncate(name, width, "")
		if i == part {
			return line
		}
		name = name[len(line):]
	}
	return ""
}

func directoryIcon(mode string) *ui.SVG {
	switch mode[0] {
	case 'd':
		return iconFolderClosed
	case 'l':
		return iconLink
	case 'b', 'c':
		return iconDrive
	default:
		return iconFile
	}
}

func drawInlineDirectory(p *ui.Painter, box ui.Rect, baseline float32, font ui.Font, fg, bg ui.Color, row *inlineDirectoryRow, labels *directoryLabels) bool {
	font.Features = "-liga,-calt"
	bold := font
	bold.Weight = 700
	cell, _ := p.MeasureText(0, ui.Span{Text: "M", Font: bold.Family, Size: bold.Size, Weight: bold.Weight})
	if cell <= 0 || box.W < 7*cell || labels == nil {
		return false
	}
	iconSpace := 2
	widths := row.table.columns(int(box.W/cell)-2-iconSpace, labels)
	theme := p.Theme()
	header := row.entry == nil
	heading := !header && row.entry.Heading != ""
	p.Clip(box, 0, func() {
		p.Fill(box, bg, 0)
		switch {
		case header || heading:
			p.Fill(box, theme.Accent.Alpha(0.17), 0)
			p.Fill(ui.Rect{X: box.X, Y: box.Y + box.H - 1, W: box.W, H: 1}, theme.Accent.Alpha(0.40), 0)
		case row.alternate:
			p.Fill(box, fg.Alpha(0.07), 0)
		default:
			p.Fill(box, fg.Alpha(0.025), 0)
		}
		drawCell := func(text string, x float32, width int, right bool, color ui.Color, face ui.Font) {
			if text == "" {
				return
			}
			area := ui.Rect{X: x, Y: box.Y, W: float32(width) * cell, H: box.H}
			glyphs := ui.Shape(text, face)
			if right && len(glyphs) > 0 {
				last := glyphs[len(glyphs)-1]
				x += max(0, area.W-last.X-last.Advance)
			}
			p.Clip(area, 0, func() { p.Glyphs(glyphs, x, box.Y+baseline, color) })
		}

		var fields [directoryColumnCount]string
		labelFont, labelColor := font, fg.Alpha(0.81)
		if header {
			fields, labelFont, labelColor = labels.text, bold, fg
		} else {
			fields = directoryFields(row.entry)
			if heading {
				fields[directoryName] = row.entry.Heading + ":"
				widths = [directoryColumnCount]int{int(box.W/cell) - 2 - iconSpace}
			}
			if row.part == 0 {
				icon := iconFolderClosed
				if !heading {
					icon = directoryIcon(row.entry.Mode)
				}
				size := max(0, min(box.H-2, font.Size, float32(iconSpace)*cell-2))
				p.Icon(icon, ui.Rect{X: box.X + cell, Y: box.Y + (box.H-size)/2, W: size, H: size}, theme.Accent)
			}
		}
		x := box.X + float32(1+iconSpace)*cell
		for col, width := range widths {
			if width == 0 {
				continue
			}
			if col == directoryName {
				drawCell(directoryNamePart(fields[col], width, row.part, row.parts), x, width, false, fg, bold)
			} else if row.part == 0 {
				separator := x - cell
				p.Fill(ui.Rect{X: separator, Y: box.Y, W: 1, H: box.H}, fg.Alpha(0.09), 0)
				right := col == directorySize || col == directoryLinks || col == directoryInode || col == directoryBlocks
				drawCell(fields[col], x, width, right, labelColor, labelFont)
			}
			x += float32(width+directoryColumnGap) * cell
		}
	})
	return true
}
