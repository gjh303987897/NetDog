//go:build !race

package plugins

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"netcatty/internal/plugins/builtin"
)

// Check large payloads against the production deadline without Go race
// instrumentation slowing every interpreter instruction. Runtime concurrency
// and smaller real guest calls are covered by the regular race-enabled tests.
func TestDefaultWASMContentDeadlines(t *testing.T) {
	m, err := OpenWithDefaults(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.StopAll()
	header := "Input #0, mov:\nDuration: 00:02:00.00\n"
	line := "frame= 300 fps=30 q=23.0 size= 1024kB time=00:00:30.00 bitrate=279.6kbits/s speed=2.00x\r"
	snapshot := header + strings.Repeat(line, ((64<<10)-len(header))/len(line))
	for i := range 3 {
		start := time.Now()
		raw, err := m.Call(builtin.FFmpegID, "terminal.snapshot", map[string]any{
			"session": "large", "text": snapshot,
		}, maxCallDuration)
		if err != nil || !strings.Contains(string(raw), `"value":0.25`) {
			t.Fatalf("large terminal snapshot %d: %s %v", i, raw, err)
		}
		t.Logf("64 KiB terminal snapshot: %v", time.Since(start))
	}
	text := "# 中文标题\n" + strings.Repeat("m", builtin.MaxText)
	text = text[:builtin.MaxText]
	start := time.Now()
	raw, err := m.Call(builtin.MarkdownID, "document.preview", map[string]any{"text": text}, maxCallDuration)
	if err != nil {
		t.Fatal(err)
	}
	var node struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &node); err != nil || node.Type != "markdown" || node.Text != text {
		t.Fatalf("maximum document changed: %v", err)
	}
	t.Logf("256 KiB Markdown: %v", time.Since(start))
	start = time.Now()
	raw, err = m.Call(builtin.MarkdownID, "terminal.snapshot", map[string]any{
		"text": "$ cat max.md\r\n" + text + "$ \r\n",
	}, maxCallDuration)
	if err != nil {
		t.Fatalf("maximum cat snapshot failed: %v", err)
	}
	var preview struct {
		View struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"view"`
	}
	if err := json.Unmarshal(raw, &preview); err != nil || preview.View.Type != "markdown" || preview.View.Text != text {
		t.Fatalf("maximum cat document changed: %v", err)
	}
	t.Logf("256 KiB automatic cat: %v", time.Since(start))
}
