package markdownpreview

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"unicode/utf8"

	"netcatty/sdk/plugin"
)

// terminalPreview is an observation, not a file access request. The host only
// supplies terminal text; command recognition and document handling run in WASM.
type terminalPreview struct {
	Token string      `json:"token"`
	Name  string      `json:"name"`
	View  plugin.Node `json:"view"`
}

// previewCat requires a completed, single-file cat followed by the same empty
// shell prompt. It never guesses where output ends using an idle timer, which
// could turn a partial transfer or an error into a document. Unrecognized shells
// and compound commands keep the normal terminal display.
func previewCat(snapshot string) *terminalPreview {
	if len(snapshot) > plugin.MaxText+(64<<10) || !utf8.ValidString(snapshot) {
		return nil
	}
	text := terminalText(snapshot)
	text = strings.TrimSuffix(text, "\n") // History terminates even the cursor row.
	lines := strings.Split(text, "\n")
	tail := lines[len(lines)-1]
	for i := len(lines) - 2; i >= 0; i-- {
		prompt, name, ok := catCommand(lines[i])
		if !ok {
			continue
		}
		if !strings.HasSuffix(tail, prompt) {
			return nil
		}
		// A later command with this prompt makes the older cat obsolete.
		for _, line := range lines[i+1 : len(lines)-1] {
			if strings.HasPrefix(line, prompt) {
				return nil
			}
		}
		body := append([]string(nil), lines[i+1:]...)
		body[len(body)-1] = strings.TrimSuffix(tail, prompt)
		content := strings.Join(body, "\n")
		if len(content) > plugin.MaxText || catError(content) {
			return nil
		}
		key := sha256.Sum256([]byte(text))
		return &terminalPreview{
			Token: fmt.Sprintf("%x", key), Name: name,
			View: plugin.Node{Type: "markdown", Text: content},
		}
	}
	return nil
}

func catCommand(line string) (prompt, name string, ok bool) {
	for i := 0; i+3 < len(line); i++ {
		if line[i:i+3] != "cat" || (line[i+3] != ' ' && line[i+3] != '\t') || !shellPrompt(line[:i]) {
			continue
		}
		name, ok = markdownCat(line[i:])
		return line[:i], name, ok
	}
	return "", "", false
}

func shellPrompt(text string) bool {
	trimmed := strings.TrimRight(text, " \t")
	if trimmed == "" || trimmed == text {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(trimmed)
	return strings.ContainsRune("$#>%❯➜", last)
}

func markdownCat(command string) (string, bool) {
	words, ok := shellWords(command)
	if !ok || len(words) < 2 || words[0] != "cat" {
		return "", false
	}
	args := words[1:]
	if args[0] == "--" {
		args = args[1:]
	}
	if len(args) != 1 || args[0] == "" || strings.HasPrefix(args[0], "-") {
		return "", false
	}
	file := strings.ReplaceAll(args[0], `\`, "/")
	name := file[strings.LastIndexByte(file, '/')+1:]
	dot := strings.LastIndexByte(name, '.')
	if dot < 0 {
		return "", false
	}
	ext := strings.ToLower(name[dot+1:])
	switch ext {
	case "md", "markdown", "mdown", "mkd", "mkdn":
		return name, true
	}
	return "", false
}

// shellWords accepts literal paths, including quotes and escaped spaces. Shell
// expansion, pipelines, redirects and formatting flags deliberately stay raw.
func shellWords(text string) ([]string, bool) {
	var words []string
	var word strings.Builder
	var quote rune
	started := false
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if strings.ContainsRune("\r\n\x00", r) {
			return nil, false
		}
		if quote != '\'' && strings.ContainsRune("$`", r) {
			return nil, false
		}
		if quote == 0 && strings.ContainsRune("|&;<>*?(){}", r) {
			return nil, false
		}
		if r == '\\' && quote != '\'' && i+1 < len(runes) &&
			strings.ContainsRune(" \t'\"\\", runes[i+1]) {
			i++
			word.WriteRune(runes[i])
			started = true
			continue
		}
		if r == '\'' || r == '"' {
			if quote == 0 {
				quote = r
				started = true
				continue
			}
			if quote == r {
				quote = 0
				continue
			}
		}
		if quote == 0 && (r == ' ' || r == '\t') {
			if started {
				words = append(words, word.String())
				word.Reset()
				started = false
			}
			continue
		}
		started = true
		word.WriteRune(r)
	}
	if quote != 0 {
		return nil, false
	}
	if started {
		words = append(words, word.String())
	}
	return words, true
}

func catError(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "cat:") || strings.HasPrefix(line, "/bin/cat:") ||
			strings.HasPrefix(line, "Get-Content:") || strings.HasPrefix(line, "Get-Content :") ||
			strings.Contains(line, "CategoryInfo") || strings.Contains(line, "FullyQualifiedErrorId") {
			return true
		}
	}
	return false
}

// History joins soft-wrapped rows already. Strip styling and OSC metadata while
// preserving document whitespace; don't feed terminal control codes to Markdown.
func terminalText(text string) string {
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
		case '\r':
			// The host's History uses CRLF, never in-place progress writes.
		case '\a', '\x00':
		default:
			out.WriteByte(text[i])
		}
	}
	return out.String()
}
