// Package ffmpeglog implements the default FFmpeg terminal progress plugin.
package ffmpeglog

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"netcatty/sdk/plugin"
)

var (
	ansi     = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\))`)
	duration = regexp.MustCompile(`Duration:\s*([0-9:.]+)`)
)

// stats reads FFmpeg's whitespace-separated key/value fields without running a
// regexp over every progress line. Full terminal snapshots contain hundreds of
// old reports; regexp submatch allocation is costly inside the WASM interpreter.
func stats(line string) [][2]string {
	fields := strings.Fields(line)
	var result [][2]string
	for i := 0; i < len(fields); i++ {
		key, value, ok := strings.Cut(fields[i], "=")
		if !ok && i+1 < len(fields) && strings.HasPrefix(fields[i+1], "=") {
			key = fields[i]
			i++
			value, ok = strings.TrimPrefix(fields[i], "="), true
		}
		if !ok {
			continue
		}
		if value == "" && i+1 < len(fields) {
			i++
			value = fields[i]
		}
		if value == "" {
			continue
		}
		switch key {
		case "frame", "fps", "q", "size", "Lsize", "time", "bitrate", "speed":
			result = append(result, [2]string{key, value})
		}
	}
	return result
}

// A complete final report supersedes every earlier metric. Keep scanning
// headers and completion/error markers, but avoid parsing hundreds of obsolete
// reports in the same snapshot. Partial and machine-readable reports retain
// the full parsing path so fields omitted by later reports are preserved.
func latestFullReport(lines []string, start int) int {
	for i := len(lines) - 1; i >= start; i-- {
		line := lines[i]
		if !strings.Contains(line, "time=") && !strings.Contains(line, "time =") {
			continue
		}
		fields := map[string]bool{}
		for _, match := range stats(line) {
			key := match[0]
			if key == "Lsize" {
				key = "size"
			}
			fields[key] = true
		}
		if len(fields) == 7 {
			return i
		}
		// This is the last time-bearing line; do not skip an older full report
		// when a newer partial report may depend on fields before it.
		break
	}
	return -1
}

// FFmpegState is one session's latest detected task. Percent and ETA are
// estimates from media time and input duration, never inferred from frame count.
type FFmpegState struct {
	Seen, Done, Failed                 bool
	Duration, Time, Speed              float64
	Frame, FPS, Size, Bitrate, Quality string
	input                              bool
}

func seconds(text string) float64 {
	parts := strings.Split(text, ":")
	if len(parts) != 3 {
		return 0
	}
	h, e1 := strconv.ParseFloat(parts[0], 64)
	m, e2 := strconv.ParseFloat(parts[1], 64)
	s, e3 := strconv.ParseFloat(parts[2], 64)
	if e1 != nil || e2 != nil || e3 != nil || h < 0 || m < 0 || s < 0 {
		return 0
	}
	n := h*3600 + m*60 + s
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	return n
}

func number(text string) float64 {
	n, err := strconv.ParseFloat(strings.TrimSuffix(text, "x"), 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
		return 0
	}
	return n
}

// Observe consumes a bounded terminal history snapshot, including CR-updated
// stats and -progress key/value output. Repeated snapshots are idempotent.
func (s *FFmpegState) Observe(text string) {
	if len(text) > plugin.MaxText {
		text = text[len(text)-plugin.MaxText:]
	}
	if strings.ContainsRune(text, '\x1b') {
		text = ansi.ReplaceAllString(text, "")
	}
	lines := strings.FieldsFunc(text, func(r rune) bool { return r == '\r' || r == '\n' })
	// A banner or input header starts a new candidate, not an encoding task.
	// Version/help commands and input inspection print these without progress.
	start := 0
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "ffmpeg version ") || strings.HasPrefix(line, "Input #0,") {
			*s = FFmpegState{input: strings.HasPrefix(line, "Input #0,")}
			start = i
		}
	}
	// Machine-readable reports print frame/fps before out_time and progress.
	// Recognize the current candidate before parsing those preceding metrics.
	// Older jobs' progress must not turn a later version banner into a task.
	for _, line := range lines[start:] {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "out_time_us=") || strings.HasPrefix(line, "out_time_ms=") ||
			line == "progress=continue" || line == "progress=end" {
			s.Seen = true
			break
		}
	}
	fullReport := latestFullReport(lines, start)
	for i, line := range lines[start:] {
		line = strings.TrimSpace(line)
		if (s.input || s.Seen) && strings.Contains(line, "Duration:") {
			if match := duration.FindStringSubmatch(line); len(match) == 2 {
				s.Duration = seconds(match[1])
			}
		}
		var matches [][2]string
		if !s.Seen || fullReport < 0 || start+i >= fullReport {
			matches = stats(line)
		}
		// Normal stats have time plus at least one other FFmpeg-specific metric.
		if len(matches) >= 2 {
			for _, match := range matches {
				if match[0] == "time" {
					s.Seen = true
					break
				}
			}
		}
		// Recent FFmpeg versions prefix the final summary with [out#...].
		finished := (strings.HasPrefix(line, "video:") || strings.HasPrefix(line, "[out#")) &&
			strings.Contains(line, "video:") && strings.Contains(line, "muxing overhead:")
		if finished {
			s.Seen = true
		}
		if !s.Seen {
			continue
		}
		for _, match := range matches {
			switch match[0] {
			case "frame":
				s.Frame = match[1]
			case "fps":
				s.FPS = match[1]
			case "q":
				s.Quality = match[1]
			case "size", "Lsize":
				s.Size = match[1]
				if match[0] == "Lsize" {
					s.Done = true
				}
			case "time":
				s.Time = seconds(match[1])
			case "bitrate":
				s.Bitrate = match[1]
			case "speed":
				s.Speed = number(match[1])
			}
		}
		key, value, ok := strings.Cut(line, "=")
		if ok {
			switch key {
			case "out_time_us", "out_time_ms":
				s.Time = number(value) / 1e6
			case "out_time":
				s.Time = seconds(value)
			case "total_size":
				s.Size = fmt.Sprintf("%.1f MiB", number(value)/(1<<20))
			}
		}
		if line == "progress=end" || finished {
			s.Done = true
		}
		if line == "progress=continue" {
			s.Done, s.Failed = false, false
		}
		if strings.Contains(line, "Conversion failed!") || strings.HasPrefix(line, "Error opening ") ||
			strings.HasPrefix(line, "Error while ") || strings.HasPrefix(line, "Exiting normally, received signal ") {
			s.Failed, s.Done = true, false
		}
	}
}

func clock(n float64) string {
	n = min(n, 999999*3600)
	return fmt.Sprintf("%02d:%02d:%02d", int(n)/3600, int(n)/60%60, int(n)%60)
}

func (s FFmpegState) View(locale string) *plugin.Node {
	// Completion belongs in the original terminal log. Returning null removes
	// both the host's progress panel and its contextual toolbar button.
	if !s.Seen || s.Done || s.Failed {
		return nil
	}
	tr := func(key string) string { return translate(locale, key) }
	fraction := 0.0
	if s.Duration > 0 {
		fraction = min(1, max(0, s.Time/s.Duration))
	}
	progress := plugin.Node{Type: "progress", Value: fraction, Indeterminate: s.Duration <= 0}
	title := "FFmpeg · " + tr("Encoding")
	if s.Duration > 0 {
		title += fmt.Sprintf(" · ≈%.1f%%", fraction*100)
	}
	metrics := []string{tr("Media time") + ": " + clock(s.Time)}
	if s.Duration > 0 {
		metrics = append(metrics, tr("Duration")+": "+clock(s.Duration))
	}
	if s.Speed > 0 {
		metrics = append(metrics, fmt.Sprintf("%s: %.2fx", tr("Speed"), s.Speed))
		if s.Duration > s.Time {
			metrics = append(metrics, tr("Estimated remaining")+": "+clock((s.Duration-s.Time)/s.Speed))
		}
	}
	for _, metric := range []struct{ key, value string }{{"Frames", s.Frame}, {"FPS", s.FPS}, {"Size", s.Size}, {"Bitrate", s.Bitrate}, {"Quality", s.Quality}} {
		if metric.value != "" && metric.value != "N/A" {
			metrics = append(metrics, tr(metric.key)+": "+metric.value)
		}
	}
	return &plugin.Node{Type: "column", Children: []plugin.Node{
		{Type: "text", Text: title}, progress, {Type: "text", Text: strings.Join(metrics, " · ")},
	}}
}

// Engine keeps the latest detected FFmpeg task for each terminal session.
// The host serializes calls and supplies bounded text snapshots.
type Engine struct{ sessions map[string]*FFmpegState }

func New() *Engine {
	return &Engine{sessions: make(map[string]*FFmpegState)}
}

func (e *Engine) Call(_ context.Context, method string, params map[string]any) (any, error) {
	id, _ := params["session"].(string)
	switch method {
	case "view.get":
		return plugin.Node{Type: "text", Text: "ffmpeg-log"}, nil
	case "session.close":
		delete(e.sessions, id)
		return true, nil
	case "terminal.snapshot":
		if id == "" {
			return nil, fmt.Errorf("session is required")
		}
		text, _ := params["text"].(string)
		locale, _ := params["locale"].(string)
		if len(text) > plugin.MaxText {
			return nil, fmt.Errorf("snapshot exceeds 256 KiB")
		}
		state := e.sessions[id]
		if state == nil {
			state = &FFmpegState{}
			e.sessions[id] = state
		}
		state.Observe(text)
		return state.View(locale), nil
	}
	return nil, fmt.Errorf("unsupported built-in method")
}
