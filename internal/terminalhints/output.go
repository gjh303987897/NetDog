// Package terminalhints observes terminal output without changing the PTY stream.
package terminalhints

import (
	"bytes"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"netdog/internal/domain"
)

const (
	maxLineBytes = 2048
	maxLogs      = 24
	snapshotTail = 24 << 10
	maxOSCBytes  = 16 << 10
)

type Level uint8

const (
	Error Level = iota
	Warning
	Keyword
)

type Log struct {
	Line       string
	Start, End int
	Level      Level
}

type Command struct {
	Running     bool
	Finished    bool
	Failed      bool
	HasExitCode bool
	ExitCode    int
	Duration    time.Duration
}

const Notification = "netdog.command"

type State struct {
	Logs          []Log
	Command       Command
	AtPrompt      bool
	Alternate     bool
	HasShellMarks bool
}

var (
	errorLevel = regexp.MustCompile(`(?i)\b(?:error|fatal|panic)\b`)
	warnLevel  = regexp.MustCompile(`(?i)\bwarn(?:ing)?\b`)
)

// Output belongs to one terminal. The PTY reader and the UI share its state.
type Output struct {
	mu      sync.Mutex
	parser  ansi.Parser
	state   State
	changed bool
	now     func() time.Time
	started time.Time
	source  int
	dir     string

	logsOn      bool
	rules       []*regexp.Regexp
	line        []byte
	cr          bool
	drop        bool
	promptInput bool
	tail        []string
}

func NewOutput() *Output {
	out := &Output{now: time.Now}
	out.parser.SetParamsSize(32)
	out.parser.SetDataSize(maxOSCBytes)
	out.parser.SetHandler(ansi.Handler{
		Print: out.print, Execute: out.control, HandleOsc: out.osc,
		HandleCsi: out.csi,
		HandleEsc: func(cmd ansi.Cmd) {
			if cmd.Final() == 'c' && cmd.Intermediate() == 0 {
				out.reset()
			}
		},
	})
	return out
}

func (out *Output) ConfigureLogs(enabled bool, rules string) {
	compiled, _ := domain.CompileTerminalLogRules(rules)
	out.mu.Lock()
	defer out.mu.Unlock()
	out.logsOn, out.rules = enabled, compiled
	out.state.Logs = nil
	out.tail = nil
	out.clearLine()
}

// Feed never modifies data. OSC markers and UTF-8 may span any number of reads.
func (out *Output) Feed(data []byte) bool {
	out.mu.Lock()
	defer out.mu.Unlock()
	out.changed = false
	for _, b := range data {
		out.parser.Advance(b)
	}
	return out.changed
}

func (out *Output) State() State {
	out.mu.Lock()
	defer out.mu.Unlock()
	state := out.state
	state.Logs = slices.Clone(state.Logs)
	return state
}

// Dir returns the last directory reported by this terminal's shell.
func (out *Output) Dir() string {
	out.mu.Lock()
	defer out.mu.Unlock()
	return out.dir
}

func (out *Output) AlternateScreen() bool {
	out.mu.Lock()
	defer out.mu.Unlock()
	return out.state.Alternate
}

// ClaimPrompt reserves the prompt until the shell reports the next one.
// Check again on submission, since output may have arrived since the last frame.
func (out *Output) ClaimPrompt() bool {
	out.mu.Lock()
	defer out.mu.Unlock()
	if !out.state.AtPrompt || out.state.Alternate {
		return false
	}
	out.state.AtPrompt = false
	return true
}

func (out *Output) Reset() {
	out.mu.Lock()
	defer out.mu.Unlock()
	out.parser.Reset()
	out.dir = ""
	out.reset()
}

func (out *Output) reset() {
	out.changed = out.changed || out.state.Command != (Command{}) || out.state.AtPrompt || out.state.Alternate
	out.state.Command = Command{}
	out.state.AtPrompt, out.state.Alternate, out.state.HasShellMarks = false, false, false
	out.started, out.source = time.Time{}, 0
	out.promptInput = false
	out.clearLine()
}

func (out *Output) print(r rune) {
	if !out.logsOn || out.state.Alternate || out.state.AtPrompt || out.promptInput {
		return
	}
	if out.cr {
		out.clearLine()
	}
	if out.drop {
		return
	}
	if utf8.RuneLen(r)+len(out.line) > maxLineBytes {
		out.drop = true
		return
	}
	// Exclude silent formatting characters from the copy shown in the UI.
	if !unicode.Is(unicode.Cf, r) {
		out.line = utf8.AppendRune(out.line, r)
	}
}

func (out *Output) control(b byte) {
	switch b {
	case '\n', '\v', '\f':
		out.finishLine()
		if b == '\n' && out.promptInput && !out.state.Alternate {
			// The echo after a prompt-end marker has finished. Even if the
			// shell never sends C, subsequent lines can be command output.
			out.promptInput = false
			out.changed = out.changed || out.state.AtPrompt
			out.state.AtPrompt = false
		}
	case '\r':
		out.cr = true
	case '\t':
		out.print(' ')
	case '\b':
		out.drop = true
	}
}

func (out *Output) csi(cmd ansi.Cmd, params ansi.Params) {
	if cmd.Prefix() == '?' && (cmd.Final() == 'h' || cmd.Final() == 'l') {
		for _, param := range params {
			if n := param.Param(0); n == 47 || n == 1047 || n == 1049 {
				alt := cmd.Final() == 'h'
				out.changed = out.changed || alt != out.state.Alternate
				out.state.Alternate = alt
				out.clearLine()
			}
		}
	}
}

func (out *Output) osc(cmd int, data []byte) {
	switch cmd {
	case 7:
		if dir, ok := bytes.CutPrefix(data, []byte("7;")); ok && len(data) < maxOSCBytes {
			out.reportDirectory(string(dir))
		}
		return
	case 9:
		if dir, ok := bytes.CutPrefix(data, []byte("9;9;")); ok && len(data) < maxOSCBytes {
			out.reportDirectory(strings.Trim(string(dir), `"`))
		}
		return
	}
	if len(data) > 128 {
		return
	}
	switch cmd {
	case 133, 633:
		_, body, ok := bytes.Cut(data, []byte(";"))
		if ok {
			out.marker(cmd, string(body))
		}
	case 777:
		if body, ok := bytes.CutPrefix(data, []byte("777;notify;"+Notification+";")); ok {
			out.marker(777, string(body))
		}
	}
}

func (out *Output) reportDirectory(report string) {
	if report == "" {
		out.dir = ""
		return
	}
	switch {
	case strings.HasPrefix(report, "file://"):
		uri, err := url.Parse(report)
		if err != nil || uri.User != nil || uri.RawQuery != "" || uri.ForceQuery || strings.Contains(report, "#") {
			return
		}
		report = uri.Path
	case strings.HasPrefix(report, "kitty-shell-cwd://"):
		_, path, ok := strings.Cut(strings.TrimPrefix(report, "kitty-shell-cwd://"), "/")
		if !ok {
			return
		}
		report = "/" + path
	}
	// The report supplies a path only. The original SSH connection owns the
	// destination, even when the report names a different host.
	if !strings.ContainsRune(report, 0) && (strings.HasPrefix(report, "/") || windowsDirectory(report)) {
		out.dir = report
	}
}

func windowsDirectory(dir string) bool {
	return len(dir) >= 3 && ('A' <= dir[0] && dir[0] <= 'Z' || 'a' <= dir[0] && dir[0] <= 'z') &&
		dir[1] == ':' && (dir[2] == '/' || dir[2] == '\\')
}

// Notify accepts the app's marker fallback for a desktop local shell. The MyGo
// local PTY publishes OSC 777 notifications but does not expose raw OSC 133.
func (out *Output) Notify(body string) bool {
	out.mu.Lock()
	defer out.mu.Unlock()
	out.changed = false
	out.marker(777, body)
	return out.changed
}

func (out *Output) marker(source int, body string) {
	if out.state.Alternate || len(body) > 128 {
		return
	}
	kind, value, extra := strings.Cut(body, ";")
	switch kind {
	case "A", "B":
		out.clearLine()
		out.promptInput = kind == "B"
		out.changed = out.changed || !out.state.AtPrompt || !out.state.HasShellMarks
		out.state.AtPrompt, out.state.HasShellMarks = true, true
		if out.state.Command.Running {
			out.state.Command = Command{}
			out.started, out.source = time.Time{}, 0
			out.changed = true
		}
	case "C":
		if out.state.Command.Running {
			return
		}
		out.clearLine()
		out.promptInput = false
		out.state.AtPrompt, out.state.HasShellMarks = false, true
		out.state.Command = Command{Running: true}
		out.started, out.source = out.now(), source
		out.changed = true
	case "D":
		if !out.state.Command.Running || out.source != source {
			return
		}
		out.finishLine()
		out.state.Command = Command{}
		duration := out.now().Sub(out.started)
		if code, err := strconv.ParseInt(value, 10, 32); extra && err == nil {
			out.state.Command = Command{Finished: true, Failed: code != 0, HasExitCode: true, ExitCode: int(code), Duration: duration}
		} else if source == 777 && (value == "ok" || value == "failed") {
			out.state.Command = Command{Finished: true, Failed: value == "failed", Duration: duration}
		}
		out.started, out.source = time.Time{}, 0
		out.changed = true
	}
}

func (out *Output) finishLine() {
	if out.logsOn && !out.drop && !out.state.Alternate && !out.state.AtPrompt && len(out.line) > 0 {
		out.match(string(out.line))
	}
	out.clearLine()
}

func (out *Output) clearLine() {
	out.line = out.line[:0]
	out.cr, out.drop = false, false
}

func (out *Output) match(line string) {
	line = strings.TrimSpace(line)
	if line == "" || len(line) > maxLineBytes {
		return
	}
	span, level := errorLevel.FindStringIndex(line), Error
	if span == nil {
		span, level = warnLevel.FindStringIndex(line), Warning
	}
	if span == nil {
		level = Keyword
		for _, rule := range out.rules {
			hit := rule.FindStringIndex(line)
			if hit != nil && hit[0] < hit[1] && (span == nil || hit[0] < span[0]) {
				span = hit
			}
		}
	}
	if span == nil {
		return
	}
	if len(out.state.Logs) == maxLogs {
		copy(out.state.Logs, out.state.Logs[1:])
		out.state.Logs = out.state.Logs[:maxLogs-1]
	}
	out.state.Logs = append(out.state.Logs, Log{strings.Clone(line), span[0], span[1], level})
	out.changed = true
}

// ObserveText is the fallback for MyGo's local PTY. Its public Text method
// returns rendered plain text, so only compare a bounded tail of snapshots.
func (out *Output) ObserveText(text string) bool {
	out.mu.Lock()
	defer out.mu.Unlock()
	if !out.logsOn {
		return false
	}
	if len(text) > snapshotTail {
		text = text[len(text)-snapshotTail:]
		if _, tail, found := strings.Cut(text, "\n"); found {
			text = tail
		} else {
			text = ""
		}
	}
	lines := strings.Split(strings.TrimRight(text, "\r\n"), "\n")
	lines = lines[max(0, len(lines)-64):]
	if slices.Equal(out.tail, lines) {
		return false
	}
	out.changed = false
	overlap := snapshotOverlap(out.tail, lines)
	// The last line can be repainted as text is entered or more bytes
	// arrive. Match it again without repeating the preceding log lines.
	if len(out.tail) > 0 {
		overlap = max(overlap, snapshotOverlap(out.tail[:len(out.tail)-1], lines))
	}
	for _, line := range lines[overlap:] {
		out.match(line)
	}
	out.tail = make([]string, len(lines))
	for i, line := range lines {
		out.tail[i] = strings.Clone(line)
	}
	return out.changed
}

func snapshotOverlap(previous, current []string) int {
	for n := min(len(previous), len(current)); n > 0; n-- {
		if slices.Equal(previous[len(previous)-n:], current[:n]) {
			return n
		}
	}
	return 0
}
