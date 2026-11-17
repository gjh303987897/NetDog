package filemanager

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var escapeKeys = map[string]string{
	"\x1b[A": "up", "\x1b[B": "down", "\x1b[C": "right", "\x1b[D": "left",
	"\x1bOA": "up", "\x1bOB": "down", "\x1bOC": "right", "\x1bOD": "left",
	"\x1b[H": "home", "\x1b[F": "end", "\x1bOH": "home", "\x1bOF": "end",
	"\x1b[1~": "home", "\x1b[4~": "end", "\x1b[5~": "pageup", "\x1b[6~": "pagedown",
	"\x1b[200~": "paste-start", "\x1b[201~": "paste-end",
}

func (s *Session) keys(m *model, input string) {
	m.inputBytes += input
	for len(m.inputBytes) > 0 {
		key := ""
		if m.inputBytes[0] == '\x1b' {
			if strings.HasPrefix(m.inputBytes, "\x1b[<") {
				end := strings.IndexAny(m.inputBytes[3:], "Mm")
				if end < 0 && len(m.inputBytes) < 64 {
					return
				}
				if end >= 0 {
					end += 4
					s.mouse(m, m.inputBytes[:end])
					m.inputBytes = m.inputBytes[end:]
					continue
				}
			}
			incomplete := false
			for encoded, name := range escapeKeys {
				if strings.HasPrefix(m.inputBytes, encoded) {
					key, m.inputBytes = name, m.inputBytes[len(encoded):]
					break
				}
				incomplete = incomplete || strings.HasPrefix(encoded, m.inputBytes)
			}
			if key == "" && incomplete {
				return
			}
			if key == "" {
				// Ignore terminal replies and unrecognized escape sequences.
				end := 1
				if strings.HasPrefix(m.inputBytes, "\x1b[") || strings.HasPrefix(m.inputBytes, "\x1bO") {
					end = 2
					for end < len(m.inputBytes) && !(m.inputBytes[end] >= 0x40 && m.inputBytes[end] <= 0x7e) {
						end++
					}
					if end == len(m.inputBytes) && end < 64 {
						return
					}
					end = min(end+1, len(m.inputBytes))
				}
				m.inputBytes = m.inputBytes[end:]
				continue
			}
		} else {
			if !utf8.FullRuneInString(m.inputBytes) {
				return
			}
			r, size := utf8.DecodeRuneInString(m.inputBytes)
			key, m.inputBytes = string(r), m.inputBytes[size:]
		}
		switch key {
		case "paste-start":
			m.pasting = true
			continue
		case "paste-end":
			m.pasting = false
			continue
		}
		if m.pasting {
			if m.Prompt != "" && len(m.Input) < 4096 && len(key) <= utf8.UTFMax {
				for _, r := range key {
					if !unicode.IsControl(r) {
						m.Input += string(r)
					}
				}
				s.inputChanged(m)
			}
			continue
		}
		s.key(m, key)
	}
}

// SGR mouse reports come from the isolated file-manager terminal only. A click
// changes the cursor, not multi-selection; Space retains its existing meaning.
func (s *Session) mouse(m *model, report string) {
	if !s.options.NativePreview || m.Busy || m.fs == nil || m.help || m.Prompt != "" ||
		m.rows < 8 || !strings.HasSuffix(report, "M") {
		return
	}
	parts := strings.Split(report[3:len(report)-1], ";")
	if len(parts) != 3 {
		return
	}
	button, e1 := strconv.Atoi(parts[0])
	x, e2 := strconv.Atoi(parts[1])
	y, e3 := strconv.Atoi(parts[2])
	if e1 != nil || e2 != nil || e3 != nil || x < 1 || x > m.cols || y < 4 || y > m.rows-3 {
		return
	}
	parent, files, _ := s.columnWidths(m.cols, m.PreviewDisabled)
	start := 1
	if parent > 0 {
		start = parent + 2
	}
	if x < start || x >= start+files {
		return
	}
	switch button {
	case 0:
		m.Cursor = min(max(0, len(m.Entries)-1), m.offset+y-4)
	case 64:
		m.Cursor = max(0, m.Cursor-3)
	case 65:
		m.Cursor = min(max(0, len(m.Entries)-1), m.Cursor+3)
	default:
		return
	}
	s.requestPreview(m)
}

func (s *Session) inputChanged(m *model) {
	if m.Prompt == "filter" {
		m.Filter = m.Input
		s.filter(m, "")
	}
}
func (s *Session) key(m *model, key string) {
	if m.Prompt != "" {
		switch key {
		case "\r", "\n":
			s.submit(m)
		case "escape", "\x03":
			if m.Prompt == "filter" {
				m.Filter = m.previousFilter
				s.filter(m, "")
			}
			m.Prompt, m.Input = "", ""
		case "\x7f", "\b":
			_, size := utf8.DecodeLastRuneInString(m.Input)
			m.Input = m.Input[:max(0, len(m.Input)-size)]
			s.inputChanged(m)
		case "\x15":
			m.Input = ""
			s.inputChanged(m)
		default:
			if utf8.RuneCountInString(key) == 1 && len(m.Input) < 4096 {
				r, _ := utf8.DecodeRuneInString(key)
				if !unicode.IsControl(r) {
					m.Input += key
					s.inputChanged(m)
				}
			}
		}
		return
	}
	if key == "q" || key == "\x03" {
		s.cancel()
		return
	}
	if key == "escape" {
		m.help, m.pending = false, ""
		return
	}
	if m.help {
		m.help = false
		return
	}
	if key == "?" {
		m.help = true
		return
	}
	if m.Busy || m.fs == nil {
		return
	}
	pending := m.pending
	m.pending = ""
	if pending == "g" {
		switch key {
		case "g":
			m.Cursor = 0
		case "h":
			s.navigate(m, "~", "")
		}
		s.requestPreview(m)
		return
	}
	switch key {
	case "k", "up":
		m.Cursor = max(0, m.Cursor-1)
	case "j", "down":
		m.Cursor = min(max(0, len(m.Entries)-1), m.Cursor+1)
	case "pageup", "\x02":
		m.Cursor = max(0, m.Cursor-max(1, m.rows-7))
	case "pagedown", "\x06":
		m.Cursor = min(max(0, len(m.Entries)-1), m.Cursor+max(1, m.rows-7))
	case "home":
		m.Cursor = 0
	case "G", "end":
		m.Cursor = max(0, len(m.Entries)-1)
	case "g":
		m.pending = "g"
	case "h", "left", "\x7f":
		s.navigate(m, m.fs.Parent(m.Path), m.Path)
	case "l", "right", "\r", "\n", "o":
		s.open(m)
	case " ":
		if e, ok := s.current(m); ok {
			if m.Selected[e.Path] {
				delete(m.Selected, e.Path)
			} else {
				m.Selected[e.Path] = true
			}
			m.Cursor = min(max(0, len(m.Entries)-1), m.Cursor+1)
		}
	case "v":
		for _, e := range m.Entries {
			if m.Selected[e.Path] {
				delete(m.Selected, e.Path)
			} else {
				m.Selected[e.Path] = true
			}
		}
	case "u":
		m.Selected = map[string]bool{}
	case "y", "d":
		m.clipboard, m.cut = s.selected(m), key == "d"
		s.notice(m, "%d items in the file clipboard.", len(m.clipboard))
	case "p":
		s.paste(m)
	case "D":
		if len(s.selected(m)) > 0 {
			s.prompt(m, "delete", "")
			s.notice(m, "Delete %d items permanently? This cannot be undone.", len(s.selected(m)))
		}
	case "r":
		if e, ok := s.current(m); ok {
			s.prompt(m, "rename", e.Name)
		}
	case "a":
		s.prompt(m, "mkdir", "")
	case ":":
		s.prompt(m, "goto", m.Path)
	case "/":
		s.prompt(m, "filter", m.Filter)
	case ".":
		m.Hidden = !m.Hidden
		s.filter(m, "")
	case "s":
		m.Sort = (m.Sort + 1) % 3
		s.filter(m, "")
	case "R", "\x12":
		s.reload(m)
	case "U":
		s.transfer(m, true)
	case "S":
		s.transfer(m, false)
	default:
		return
	}
	s.requestPreview(m)
}
