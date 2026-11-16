package builtin

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"netcatty/internal/i18n"
	"netcatty/sdk/plugin"
)

var (
	ansi     = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\))`)
	stat     = regexp.MustCompile(`(?:^|\s)(frame|fps|q|size|Lsize|time|bitrate|speed)\s*=\s*(\S+)`)
	duration = regexp.MustCompile(`Duration:\s*([0-9:.]+)`)
)

// FFmpegState is one session's latest detected task. Percent and ETA are
// estimates from media time and input duration, never inferred from frame count.
type FFmpegState struct {
	Seen, Done, Failed                 bool
	Duration, Time, Speed              float64
	Frame, FPS, Size, Bitrate, Quality string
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
	if len(text) > MaxText {
		text = text[len(text)-MaxText:]
	}
	text = ansi.ReplaceAllString(text, "")
	lines := strings.FieldsFunc(text, func(r rune) bool { return r == '\r' || r == '\n' })
	// Start at the newest explicit invocation/input, ignoring older jobs.
	start := 0
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "ffmpeg version ") || strings.HasPrefix(strings.TrimSpace(line), "Input #0,") {
			*s = FFmpegState{Seen: true}
			start = i
		}
	}
	// Machine-readable reports print frame/fps before out_time and progress.
	// Recognize the complete snapshot before parsing those preceding metrics.
	machine := strings.Contains(text, "out_time_us=") || strings.Contains(text, "out_time_ms=") ||
		strings.Contains(text, "progress=continue") || strings.Contains(text, "progress=end")
	if machine {
		s.Seen = true
	}
	for _, line := range lines[start:] {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Input #0,") {
			s.Seen = true
		}
		if match := duration.FindStringSubmatch(line); len(match) == 2 && s.Seen {
			s.Duration = seconds(match[1])
		}
		matches := stat.FindAllStringSubmatch(line, -1)
		// Normal stats have time plus at least one other FFmpeg-specific metric.
		if strings.Contains(line, "time=") && len(matches) >= 2 {
			s.Seen = true
		}
		if strings.HasPrefix(line, "out_time_us=") || line == "progress=continue" || line == "progress=end" {
			s.Seen = true
		}
		if !s.Seen {
			continue
		}
		for _, match := range matches {
			switch match[1] {
			case "frame":
				s.Frame = match[2]
			case "fps":
				s.FPS = match[2]
			case "q":
				s.Quality = match[2]
			case "size", "Lsize":
				s.Size = match[2]
			case "time":
				s.Time = seconds(match[2])
			case "bitrate":
				s.Bitrate = match[2]
			case "speed":
				s.Speed = number(match[2])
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
		if line == "progress=end" || strings.HasPrefix(line, "video:") && strings.Contains(line, "muxing overhead:") {
			s.Done = true
		}
		if line == "progress=continue" {
			s.Done, s.Failed = false, false
		}
		if strings.Contains(line, "Conversion failed!") || strings.HasPrefix(line, "Error opening ") ||
			strings.HasPrefix(line, "Error while ") {
			s.Failed, s.Done = true, false
		}
	}
}

func clock(n float64) string {
	n = min(n, 999999*3600)
	return fmt.Sprintf("%02d:%02d:%02d", int(n)/3600, int(n)/60%60, int(n)%60)
}

func (s FFmpegState) View(locale string) *plugin.Node {
	if !s.Seen {
		return nil
	}
	tr := func(key string, args ...any) string { return i18n.Tr(locale, key, args...) }
	status := tr("Encoding")
	if s.Done {
		status = tr("Finished")
	}
	if s.Failed {
		status = tr("Failed")
	}
	fraction := 0.0
	if s.Duration > 0 {
		fraction = min(1, max(0, s.Time/s.Duration))
	}
	if s.Done {
		fraction = 1
	}
	progress := plugin.Node{Type: "progress", Value: fraction, Indeterminate: s.Duration <= 0 && !s.Done && !s.Failed}
	title := "FFmpeg · " + status
	if s.Duration > 0 {
		title += fmt.Sprintf(" · ≈%.1f%%", fraction*100)
	}
	metrics := []string{tr("Media time") + ": " + clock(s.Time)}
	if s.Duration > 0 {
		metrics = append(metrics, tr("Duration")+": "+clock(s.Duration))
	}
	if s.Speed > 0 {
		metrics = append(metrics, fmt.Sprintf("%s: %.2fx", tr("Speed"), s.Speed))
		if s.Duration > s.Time && !s.Done && !s.Failed {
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

type ffmpegEngine struct{ sessions map[string]*FFmpegState }

func (e *ffmpegEngine) Call(_ context.Context, method string, params map[string]any) (any, error) {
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
		if len(text) > MaxText {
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
