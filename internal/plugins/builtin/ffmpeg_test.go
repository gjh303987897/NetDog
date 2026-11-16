package builtin

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
)

const normalLog = "ffmpeg version test\nInput #0, mov, from 'input.mp4':\n  Duration: 00:02:00.00, start: 0.000000, bitrate: 1000 kb/s\n" +
	"\x1b[32mframe=  300 fps=30.0 q=23.0 size=    1024kB time=00:00:30.00 bitrate=279.6kbits/s speed=2.00x\x1b[0m\r"

func TestFFmpegNormalStatsAndNativeProgress(t *testing.T) {
	var s FFmpegState
	s.Observe(normalLog)
	if !s.Seen || s.Duration != 120 || s.Time != 30 || s.Speed != 2 || s.Frame != "300" || s.FPS != "30.0" || s.Size != "1024kB" {
		t.Fatalf("parsed state=%+v", s)
	}
	node := s.View("zh-Hans")
	if node.Children[1].Type != "progress" || node.Children[1].Value != 0.25 || node.Children[1].Indeterminate {
		t.Fatal("incorrect progress fraction")
	}
	raw, _ := json.Marshal(node)
	for _, text := range []string{"正在编码", "≈25.0%", "预计剩余: 00:00:45", "帧数: 300"} {
		if !strings.Contains(string(raw), text) {
			t.Fatalf("missing %q in %s", text, raw)
		}
	}
	s.Observe(normalLog)
	if s.View("en").Children[1].Value != 0.25 {
		t.Fatal("repeated snapshot changed progress")
	}
	s.Observe(normalLog + "video:123kB audio:1kB subtitle:0kB muxing overhead: 0.1%\n")
	if !s.Done || s.View("en").Children[1].Value != 1 {
		t.Fatal("final stats did not finish")
	}
}

func TestFFmpegMachineProgressAndUnknownDuration(t *testing.T) {
	var s FFmpegState
	s.Observe("frame=42\nfps=24.0\nout_time_us=12500000\nout_time_ms=12500000\nout_time=00:00:12.500000\ntotal_size=1048576\nspeed=1.25x\nprogress=continue\n")
	if !s.Seen || s.Frame != "42" || s.FPS != "24.0" || s.Time != 12.5 || s.Speed != 1.25 || s.Size != "1.0 MiB" {
		t.Fatalf("machine state=%+v", s)
	}
	if !s.View("en").Children[1].Indeterminate {
		t.Fatal("unknown duration fabricated a percentage")
	}
	s.Observe("out_time_us=13000000\nprogress=end\n")
	if !s.Done || s.View("en").Children[1].Value != 1 {
		t.Fatal("progress=end did not finish")
	}
	s.Observe("out_time_us=13000000\nprogress=end\nout_time_us=1000000\nprogress=continue\n")
	if s.Done || s.Time != 1 {
		t.Fatal("a new machine-readable job stayed finished")
	}
}

func TestFFmpegResetsOnNextInputAndRejectsNonFiniteStats(t *testing.T) {
	var s FFmpegState
	s.Observe(normalLog + "progress=end\n")
	s.Observe(normalLog + "progress=end\nInput #0, lavfi, from 'new-input':\nDuration: N/A\nframe= 1 fps=NaN time=00:00:01.00 speed=Infx\n")
	if s.Done || s.Duration != 0 || s.Speed != 0 || s.Time != 1 {
		t.Fatalf("previous task leaked: %+v", s)
	}
	if math.IsInf(s.View("en").Children[1].Value, 0) {
		t.Fatal("non-finite progress")
	}
	s.Observe("Conversion failed!\n")
	if !s.Failed || s.Done {
		t.Fatal("failure was reported as completed")
	}
	var unrelated FFmpegState
	unrelated.Observe("hello world\nDuration: 00:00:10.00\n")
	if unrelated.View("en") != nil {
		t.Fatal("unrelated terminal text created a task")
	}
}

func TestBuiltinModulesKeepSessionsSeparateAndBoundContent(t *testing.T) {
	engine, _ := New(FFmpegID)
	one, err := engine.Call(context.Background(), "terminal.snapshot", map[string]any{"session": "one", "text": normalLog})
	if err != nil || one == nil {
		t.Fatal(err)
	}
	two, err := engine.Call(context.Background(), "terminal.snapshot", map[string]any{"session": "two", "text": "unrelated"})
	data, _ := json.Marshal(two)
	if err != nil || string(data) != "null" {
		t.Fatal("terminal state crossed sessions")
	}
	_, _ = engine.Call(context.Background(), "session.close", map[string]any{"session": "one"})
	one, _ = engine.Call(context.Background(), "terminal.snapshot", map[string]any{"session": "one", "text": "unrelated"})
	data, _ = json.Marshal(one)
	if string(data) != "null" {
		t.Fatal("closed session was retained")
	}
	md, _ := New(MarkdownID)
	if _, err := md.Call(context.Background(), "document.preview", map[string]any{"text": strings.Repeat("x", MaxText+1)}); err == nil {
		t.Fatal("unbounded document accepted")
	}
}
