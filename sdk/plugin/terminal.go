package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode/utf8"
)

const MaxLensSnapshot = 64 << 10

type TerminalLens struct {
	Token string `json:"token"`
	View  Node   `json:"view"`
}

func NewTerminalLens(snapshot string, view Node) *TerminalLens {
	hash := sha256.Sum256([]byte(snapshot))
	return &TerminalLens{Token: hex.EncodeToString(hash[:]), View: view}
}

// CompletedTerminalCommand reads the latest command only. The snapshot is
// terminal history, with soft-wrapped rows already joined by the host.
func CompletedTerminalCommand(snapshot string) (command, output string, ok bool) {
	if len(snapshot) > MaxLensSnapshot || !utf8.ValidString(snapshot) {
		return "", "", false
	}
	text := strings.TrimSuffix(TerminalText(snapshot), "\n")
	before, prompt, found := cutLastLine(text)
	if !found {
		return "", "", false
	}
	marker := strings.TrimRight(prompt, " \t")
	last, _ := utf8.DecodeLastRuneInString(marker)
	if marker == prompt || !strings.ContainsRune("$#>%❯➜", last) {
		return "", "", false
	}
	for end := len(before); end >= 0; {
		previous, line, more := cutLastLine(before[:end])
		if command, yes := strings.CutPrefix(line, prompt); yes {
			command = strings.TrimSpace(command)
			start := end + 1
			if start > len(before) {
				start = len(before)
			}
			return command, before[start:], command != ""
		}
		if !more {
			break
		}
		end = len(previous)
	}
	return "", "", false
}

// TerminalText strips styles and terminal metadata while preserving whitespace.
func TerminalText(text string) string {
	var out strings.Builder
	out.Grow(len(text))
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\x1b':
			if i+1 >= len(text) {
				continue
			}
			i++
			switch text[i] {
			case '[':
				for i+1 < len(text) {
					i++
					if text[i] >= '@' && text[i] <= '~' {
						break
					}
				}
			case ']':
				for i+1 < len(text) {
					i++
					if text[i] == '\a' {
						break
					}
					if text[i] == '\x1b' && i+1 < len(text) && text[i+1] == '\\' {
						i++
						break
					}
				}
			}
		case '\r', '\a', '\x00':
		default:
			out.WriteByte(text[i])
		}
	}
	return out.String()
}

func cutLastLine(text string) (string, string, bool) {
	i := strings.LastIndexByte(text, '\n')
	if i < 0 {
		return "", text, false
	}
	return text[:i], text[i+1:], true
}
