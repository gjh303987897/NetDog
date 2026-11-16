package ffmpeglog

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"netcatty/sdk/plugin"
)

const normalLog = "ffmpeg version test\nInput #0, mov, from 'input.mp4':\n  Duration: 00:02:00.00, start: 0.000000, bitrate: 1000 kb/s\n" +
	"\x1b[32mframe=  300 fps=30.0 q=23.0 size=    1024kB time=00:00:30.00 bitrate=279.6kbits/s speed=2.00x\x1b[0m\r"

func TestFFmpegIgnoresVersionHelpAndInputMetadata(t *testing.T) {
	const banner = "ffmpeg version 9.0.2-full_build Copyright FFmpeg developers\r\n" +
		"built with gcc 16.0.0\r\nconfiguration: --enable-gpl --enable-version3\r\n" +
		"libavutil 60.0.0 / 60.0.0\r\n"
	for name, output := range map[string]string{
		"version": "PS D:\\st\\test> ffmpeg --version\r\n" + banner,
		"help":    banner + "Hyper fast Audio and Video encoder\nusage: ffmpeg [options] output\n",
		"input":   banner + "Input #0, mov, from 'input.mp4':\nDuration: 00:02:00.00\nAt least one output file must be specified\n",
	} {
		t.Run(name, func(t *testing.T) {
			var s FFmpegState
			s.Observe(output)
			if s.Seen || s.View("zh-Hans") != nil {
				t.Fatalf("informational output was recognized as encoding: %+v", s)
			}
			// A repeated full snapshot must not promote metadata into progress.
			s.Observe(output)
			if s.View("en") != nil {
				t.Fatal("repeated informational output created a task")
			}
		})
	}
}

func TestFFmpegWaitsForProgressAndKeepsInputDuration(t *testing.T) {
	var s FFmpegState
	s.Observe("ffmpeg version test\n")
	s.Observe("Input #0, mov, from 'input.mp4':\nDuration: 00:02:00.00\n")
	if s.View("en") != nil || s.Duration != 120 {
		t.Fatalf("input metadata should be retained without displaying a task: %+v", s)
	}
	s.Observe("frame=300 fps=30 time=00:00:30.00 speed=2x\n")
	if !s.Seen || s.View("en").Children[1].Value != 0.25 {
		t.Fatalf("real progress lost the input duration: %+v", s)
	}
}

func TestFFmpegVersionAfterPreviousJobClearsTask(t *testing.T) {
	for name, previous := range map[string]string{
		"normal":  normalLog + "video:123kB audio:1kB muxing overhead: 0.1%\n",
		"machine": "frame=300\nout_time_us=30000000\nprogress=end\n",
	} {
		t.Run(name, func(t *testing.T) {
			var s FFmpegState
			s.Observe(previous)
			if !s.Seen || !s.Done || s.View("en") != nil {
				t.Fatal("previous completed task was not closed")
			}
			s.Observe(previous + "ffmpeg version 9.0.2-full_build\nconfiguration: --enable-gpl\n")
			if s.Seen || s.Done || s.Failed || s.View("en") != nil {
				t.Fatalf("previous task leaked into a version query: %+v", s)
			}
		})
	}
}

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
	if !s.Done || s.View("en") != nil {
		t.Fatal("final stats did not close the progress view")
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
	if !s.Done || s.View("en") != nil {
		t.Fatal("progress=end did not close the progress view")
	}
	s.Observe("out_time_us=13000000\nprogress=end\nout_time_us=1000000\nprogress=continue\n")
	if s.Done || s.Time != 1 {
		t.Fatal("a new machine-readable job stayed finished")
	}
}

func TestFFmpegClosesFinishedFailedAndInterruptedTasks(t *testing.T) {
	for name, end := range map[string]string{
		"summary":    "video:123kB audio:1kB subtitle:0kB muxing overhead: 0.1%\n",
		"prefixed":   "[out#0/mp4 @ 0x1234] video:123kB audio:1kB muxing overhead: 0.1%\n",
		"last stats": "frame= 1200 fps=30 q=-1.0 Lsize= 4096kB time=00:02:00.00 bitrate=279kbits/s speed=2x\n",
		"machine":    "out_time_us=120000000\nprogress=end\n",
		"failure":    "Conversion failed!\n",
		"output":     "Error opening output file result.mp4.\n",
		"interrupt":  "Exiting normally, received signal 2.\n",
	} {
		t.Run(name, func(t *testing.T) {
			var s FFmpegState
			s.Observe(normalLog)
			if s.View("en") == nil {
				t.Fatal("running task is hidden")
			}
			finished := normalLog + end
			s.Observe(finished)
			if (!s.Done && !s.Failed) || s.View("en") != nil {
				t.Fatalf("finished task left progress open: %+v", s)
			}
			s.Observe(finished + "$ echo next command\nnext command\n$ ")
			if s.View("zh-Hans") != nil {
				t.Fatal("retained terminal history reopened completed progress")
			}
			s.Observe(finished + normalLog)
			if s.View("en") == nil || s.Done || s.Failed {
				t.Fatal("next task did not open fresh progress")
			}
		})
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

func TestFFmpegKeepsSessionsSeparateAndBoundsContent(t *testing.T) {
	engine := New()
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
	if _, err := engine.Call(context.Background(), "terminal.snapshot",
		map[string]any{"session": "one", "text": strings.Repeat("x", plugin.MaxText+1)}); err == nil {
		t.Fatal("unbounded terminal snapshot accepted")
	}
}

func TestFFmpegStatsWhitespace(t *testing.T) {
	for _, line := range []string{
		"frame=300 fps=30 q=23 size=1024kB time=00:00:30.00 bitrate=279.6kbits/s speed=2.00x",
		"frame= 300 fps= 30 q= 23 size= 1024kB time= 00:00:30.00 bitrate= 279.6kbits/s speed= 2.00x",
		"frame = 300\tfps =30\tq =23 size = 1024kB time =00:00:30.00 bitrate =279.6kbits/s speed =2.00x",
	} {
		var s FFmpegState
		s.Observe(line)
		if !s.Seen || s.Frame != "300" || s.FPS != "30" || s.Quality != "23" ||
			s.Size != "1024kB" || s.Time != 30 || s.Bitrate != "279.6kbits/s" || s.Speed != 2 {
			t.Fatalf("line=%q state=%+v", line, s)
		}
	}
}

func TestFFmpegLatestStatsPreservePartialReportsAndErrors(t *testing.T) {
	full := "frame=400 fps=24 q=21 size=2048kB time=00:00:40.00 bitrate=300kbits/s speed=3x\n"
	var s FFmpegState
	s.Observe(normalLog + "Conversion failed!\n" + full)
	if !s.Failed || s.Time != 40 || s.Size != "2048kB" || s.Frame != "400" {
		t.Fatalf("latest complete report lost an error or metric: %+v", s)
	}
	s.Observe(normalLog + "frame=400 fps=24 time=00:00:40.00\n")
	if s.Time != 40 || s.Frame != "400" || s.Size != "1024kB" || s.Quality != "23.0" || s.Failed {
		t.Fatalf("partial report lost earlier fields: %+v", s)
	}
	s.Observe(normalLog + full + "out_time_us=45000000\nfps=20\nprogress=end\n")
	if s.Time != 45 || s.FPS != "20" || !s.Done {
		t.Fatalf("machine report after full stats was ignored: %+v", s)
	}
}
