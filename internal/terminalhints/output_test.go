package terminalhints

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestStreamingTerminalHighlights(t *testing.T) {
	output := NewOutput()
	output.ConfigureLogs(true, "数据库\n/HTTP 5[0-9]{2}/")
	now := time.Unix(0, 0)
	output.now = func() time.Time { return now }
	for _, chunk := range []string{"\x1b]63", "3;A\x1b", "\\demo$ \x1b]633;B\a", "echo error\r\n\x1b]633;C\a", "\x1b[31mER", "ROR\x1b[0m 读", "取失败\r\n", "warning: retry\r\n", "数据库断开\n", "proxy HTTP 503", "\x1b]633;D;"} {
		for i := 0; i < len(chunk); i++ {
			output.Feed([]byte{chunk[i]})
		}
	}
	if state := output.State(); !state.Command.Running || state.AtPrompt {
		t.Fatalf("incomplete end mark changed command state: %+v", state)
	}
	now = now.Add(2300 * time.Millisecond)
	output.Feed([]byte("7\x1b\\\x1b]633;A\a"))
	state := output.State()
	if !state.Command.Failed || state.Command.ExitCode != 7 || !state.Command.HasExitCode ||
		state.Command.Duration != 2300*time.Millisecond || !state.AtPrompt {
		t.Fatalf("unexpected command state: %+v", state)
	}
	expected := []struct {
		line, match string
		level       Level
	}{
		{"ERROR 读取失败", "ERROR", Error},
		{"warning: retry", "warning", Warning},
		{"数据库断开", "数据库", Keyword},
		{"proxy HTTP 503", "HTTP 503", Keyword},
	}
	if len(state.Logs) != len(expected) {
		t.Fatalf("unexpected matching lines: %+v", state.Logs)
	}
	for i, want := range expected {
		entry := state.Logs[i]
		if entry.Line != want.line || entry.Line[entry.Start:entry.End] != want.match || entry.Level != want.level {
			t.Errorf("entry %d = %+v, want %+v", i, entry, want)
		}
	}
}

func TestTerminalPromptAndReconnect(t *testing.T) {
	output := NewOutput()
	output.ConfigureLogs(true, "")
	if output.ClaimPrompt() {
		t.Fatal("claimed a prompt without shell markers")
	}
	output.Feed([]byte("\x1b]133;A\a"))
	if !output.ClaimPrompt() || output.ClaimPrompt() {
		t.Fatal("prompt can only be claimed once")
	}
	output.Feed([]byte("\x1b]133;C\a\x1b[?1049h\x1b]133;A\avim error\r\n"))
	if state := output.State(); !state.Alternate || !state.Command.Running || output.ClaimPrompt() || len(state.Logs) != 0 {
		t.Fatalf("alternate screen accepted a prompt or output: %+v", state)
	}
	output.Feed([]byte("\x1b[?1049lERROR after vim\r\n\x1b]133;D;"))
	output.Reset()
	output.Feed([]byte("0\a"))
	if state := output.State(); state.Command != (Command{}) || state.Alternate || state.HasShellMarks ||
		state.AtPrompt || len(state.Logs) != 1 || state.Logs[0].Line != "ERROR after vim" {
		t.Fatalf("reconnect should reset the parser and prompt but keep prior highlights: %+v", state)
	}
}

func TestTerminalDirectoryReports(t *testing.T) {
	output := NewOutput()
	for _, part := range []string{"\x1b]7;file://target/work/", "%E6%96%87%20a%25", "%23\x1b", "\\"} {
		output.Feed([]byte(part))
	}
	if dir := output.Dir(); dir != "/work/文 a%#" {
		t.Fatalf("decoded directory = %q", dir)
	}
	for _, invalid := range []string{
		"file://target", "file:///wrong%GG", "file:///wrong%00", "file:///wrong#fragment",
		"relative", "https://elsewhere/work", "file:///" + strings.Repeat("a", maxOSCBytes),
	} {
		output.Feed([]byte("\x1b]7;" + invalid + "\a"))
	}
	if dir := output.Dir(); dir != "/work/文 a%#" {
		t.Fatalf("invalid report overwrote the directory: %q", dir)
	}
	output.Feed([]byte("\x1b]7;kitty-shell-cwd://target/work/100%\a\x1bc"))
	if dir := output.Dir(); dir != "/work/100%" {
		t.Fatalf("terminal reset lost Kitty's directory report: %q", dir)
	}
	output.Feed([]byte("\x1b]9;9;\"C:\\Work Files\"\a"))
	if dir := output.Dir(); dir != `C:\Work Files` {
		t.Fatalf("Windows directory = %q", dir)
	}
	output.Reset()
	if output.Dir() != "" {
		t.Fatal("reconnect retained the old shell directory")
	}
}

func TestCommandResultsDoNotGuessExitStatus(t *testing.T) {
	for _, mark := range []string{"D", "D;", "D;nan", "D;0;1", "D;9999999999"} {
		t.Run(mark, func(t *testing.T) {
			output := NewOutput()
			output.Feed([]byte("\x1b]133;C\a\x1b]133;" + mark + "\a"))
			if state := output.State(); state.Command != (Command{}) || state.AtPrompt {
				t.Fatalf("incomplete exit status was treated as ready: %+v", state)
			}
			output.Feed([]byte("\x1b]133;A\a"))
			if !output.ClaimPrompt() {
				t.Fatal("valid prompt marker did not restore input")
			}
		})
	}
	output := NewOutput()
	output.Feed([]byte("\x1b]133;C\a\x1b]777;notify;netdog.command;C\a"))
	if output.Feed([]byte("\x1b]777;notify;netdog.command;D;5\a")) || !output.State().Command.Running {
		t.Fatal("duplicate shell integration changed the active command")
	}
	output.Notify("A")
	output.Notify("C")
	output.Notify("D;failed")
	if result := output.State().Command; !result.Finished || !result.Failed || result.HasExitCode {
		t.Fatalf("PowerShell boolean result was not preserved: %+v", result)
	}
}

func TestTerminalHighlightsKeepBoundedHistory(t *testing.T) {
	output := NewOutput()
	output.ConfigureLogs(true, "")
	for i := range 40 {
		output.Feed(fmt.Appendf(nil, "WARN item %d\n", i))
	}
	if logs := output.State().Logs; len(logs) != 24 || logs[0].Line != "WARN item 16" || logs[23].Line != "WARN item 39" {
		t.Fatalf("unexpected log history: %+v", logs)
	}
	output.Feed([]byte("WARN " + strings.Repeat("x", 3000) + "\n"))
	if logs := output.State().Logs; logs[0].Line != "WARN item 16" {
		t.Fatal("a truncated line should not displace a useful highlight")
	}
	output.ConfigureLogs(true, "")
	output.ObserveText("header\nWARN again\n")
	output.ObserveText("header\nWARN again\nprompt$ e")
	output.ObserveText("header\nWARN again\nprompt$ echo\nERROR now\n")
	output.ObserveText("WARN again\nprompt$ echo\nERROR now\n")
	if logs := output.State().Logs; len(logs) != 2 || logs[1].Line != "ERROR now" {
		t.Fatalf("unchanged lines repeated between local snapshots: %+v", logs)
	}
}
