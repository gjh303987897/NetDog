package filemanager

import (
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/text/width"

	"netdog/internal/domain"
)

// safeText keeps untrusted filenames and previews from emitting terminal
// commands (including OSC clipboard, title and Markdown notifications).
func safeText(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return '\uFFFD'
		}
		return r
	}, text)
}
func cellWidth(r rune) int {
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) {
		return 0
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	}
	return 1
}
func fit(text string, cells int) string {
	if cells <= 0 {
		return ""
	}
	var out strings.Builder
	used := 0
	for _, r := range safeText(text) {
		n := cellWidth(r)
		if used+n > cells {
			break
		}
		out.WriteRune(r)
		used += n
	}
	out.WriteString(strings.Repeat(" ", cells-used))
	return out.String()
}
func entryText(entry domain.FileEntry) string {
	name := entry.Name
	if entry.Mode.IsDir() {
		name += "/"
	} else if entry.Mode.Type() != 0 {
		name += "@"
	}
	return name
}

func (s *Session) columnWidths(cols int, previewDisabled bool) (parent, files, preview int) {
	files = cols
	if s.options.NativePreview || previewDisabled {
		if cols >= 80 {
			parent = cols / 3
			files = cols - parent - 1
		}
	} else if cols >= 100 {
		parent, files = cols/5, cols*2/5
		preview = cols - parent - files - 2
	} else if cols >= 70 {
		files = cols / 2
		preview = cols - files - 1
	}
	return
}

func (s *Session) render(m *model) string {
	var out strings.Builder
	// Any earlier frame may have been coalesced before the emulator read it.
	out.WriteString("\x1b[?1049h\x1b[?2004h\x1b[?25l\x1b[H\x1b[2J")
	if s.options.NativePreview {
		out.WriteString("\x1b[?1000h\x1b[?1006h")
	}
	row := func(text string) {
		out.WriteString(fit(text, m.cols))
		out.WriteString("\x1b[0m\r\n")
	}
	row(s.text("File manager") + " · " + m.Title)
	row(m.Path)
	status := m.Notice
	if s.options.OnNotice != nil && !m.Busy && m.noticeKey != "Ready" {
		status = ""
	}
	if m.rows < 8 {
		out.Reset()
		out.WriteString("\x1b[?1049h\x1b[?2004h\x1b[?25l\x1b[H\x1b[2J")
		lines := []string{s.text("File manager") + " · " + m.Path, status}
		if e, ok := s.current(m); ok {
			lines[1] = entryText(e)
		}
		if m.Prompt != "" {
			lines[1] = s.label(promptSource(m.Prompt)) + ": " + m.Input
		}
		for i := range m.rows {
			if i > 0 {
				out.WriteString("\r\n")
			}
			line := ""
			if i < len(lines) {
				line = lines[i]
			}
			out.WriteString(fit(line, m.cols))
		}
		return out.String()
	}
	if m.help {
		row(s.text("File manager keyboard shortcuts"))
		for i, text := range []string{
			"h / ←  " + s.text("Parent directory"),
			"l / → / Enter  " + s.text("Enter directory or open with the default application"),
			"j / k / ↑ / ↓ / PgUp / PgDn  " + s.text("Move selection"),
			"gg / G / gh  " + s.text("First / last / home directory"),
			"Space / v / u  " + s.text("Select / invert / clear selection"),
			"y / d / p  " + s.text("Copy / cut / paste"),
			"r / a / D  " + s.text("Rename / new directory / delete permanently"),
			"/ / . / s / R  " + s.text("Filter / hidden files / sort / refresh"),
			":  " + s.text("Go to directory"),
			"U / S  " + s.text("Upload / download (SSH)"),
			"Ctrl+U  " + s.text("Clear prompt input"),
			"q / Ctrl+C  " + s.text("Return to shell and cancel pending work"),
			s.text("Remote files open as local copies; changes are not uploaded."),
			s.text("Press any key to return."),
		} {
			if i >= m.rows-5 {
				break
			}
			row(text)
		}
		return out.String()
	}
	body := max(1, m.rows-6)
	if m.Cursor < m.offset {
		m.offset = m.Cursor
	}
	if m.Cursor >= m.offset+body {
		m.offset = m.Cursor - body + 1
	}
	m.offset = max(0, min(m.offset, max(0, len(m.Entries)-body)))
	parentWidth, listWidth, previewWidth := s.columnWidths(m.cols, m.PreviewDisabled)
	header := ""
	if parentWidth > 0 {
		header += fit(s.text("Parent directory"), parentWidth) + "│"
	}
	header += fit(s.text("Files"), listWidth)
	if previewWidth > 0 {
		header += "│" + fit(s.text("Preview"), previewWidth)
	}
	row(header)
	parents := domain.FileEntries(m.Parent, "", m.Hidden, domain.FileSortName)
	parentOffset := 0
	for i, e := range parents {
		if e.Path == m.Path {
			parentOffset = max(0, i-body/2)
			break
		}
	}
	previewLines := strings.Split(strings.ReplaceAll(m.Preview, "\r\n", "\n"), "\n")
	for i := range body {
		if parentWidth > 0 {
			text := ""
			if n := i + parentOffset; n < len(parents) {
				text = entryText(parents[n])
			}
			out.WriteString(fit(text, parentWidth) + "│")
		}
		index := i + m.offset
		if index < len(m.Entries) {
			entry := m.Entries[index]
			marker := "  "
			if m.Selected[entry.Path] {
				marker = "* "
			}
			if index == m.Cursor {
				out.WriteString("\x1b[7m")
			} else if entry.Mode.IsDir() {
				out.WriteString("\x1b[36m")
			}
			out.WriteString(fit(marker+entryText(entry), listWidth))
			out.WriteString("\x1b[0m")
		} else {
			text := ""
			if i == 0 && len(m.Entries) == 0 {
				text = s.text("No files")
			}
			out.WriteString(fit(text, listWidth))
		}
		if previewWidth > 0 {
			text := ""
			if i < len(previewLines) {
				text = previewLines[i]
			}
			out.WriteString("│" + fit(text, previewWidth))
		}
		out.WriteString("\r\n")
	}
	metadata := s.text("%d files · %d selected", len(m.Entries), len(m.Selected))
	if entry, ok := s.current(m); ok {
		metadata += fmt.Sprintf(" · %s · %d B · %s", entry.Mode, entry.Size, entry.Modified.Format("2006-01-02 15:04"))
	}
	row(metadata)
	if m.Prompt != "" {
		row(s.label(promptSource(m.Prompt)) + ": " + m.Input + "▏")
	} else {
		row(status)
	}
	// No final newline: it would scroll the entire full-screen layout.
	out.WriteString(fit(s.text("h/l navigate · j/k move · Space select · y copy · d cut · p paste · ? help · q shell"), m.cols))
	return out.String()
}
