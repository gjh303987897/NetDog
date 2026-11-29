package app

import (
	"bufio"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	"netdog/internal/domain"
	"netdog/internal/testutil/sshtest"
)

func TestTerminalHintsSSH(t *testing.T) {
	for _, platform := range []string{"desktop", "android", "ios"} {
		t.Run(platform, func(t *testing.T) {
			channels := make(chan ssh.Channel, 1)
			received := make(chan string, 8)
			server := sshtest.StartWithTerminal(t, "shell", nil, func(_ string, ch ssh.Channel) uint32 {
				channels <- ch
				reader := bufio.NewReader(ch)
				for {
					line, err := reader.ReadString('\r')
					if err != nil {
						return 0
					}
					received <- line
				}
			})
			a := New()
			defer a.CloseAll()
			if platform != "desktop" {
				a.MobileWindowOptions(platform)
			}
			a.Settings.Language = domain.LanguageEnglish
			a.Settings.VerifyHostKeys = false
			host := server.Host
			host.TerminalLogRules = "/HTTP 5[0-9]{2}/"
			a.Hosts = []domain.Host{host}
			width := 980
			if platform == "android" {
				width = 360
			} else if platform == "ios" {
				width = 840
			}
			tester := ui.NewTester(a.View, width, 780)
			click := func(label string) {
				t.Helper()
				if err := tester.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			if platform == "desktop" {
				a.OpenHost(host)
			} else {
				if platform == "android" {
					click("Hosts")
				}
				click(host.Label)
			}
			id := a.Active
			waitSSHState(t, a, func() bool { return a.sessionConns[id] != nil })
			tester.Frame()
			session, _ := a.session(id)
			toggleHints := func() {
				t.Helper()
				if platform == "desktop" {
					chooseTabMenuItem(t, tester, session.Title, "Terminal hints")
				} else {
					click("Terminal hints")
				}
			}
			hasHintsAction := func() bool {
				t.Helper()
				if platform == "desktop" {
					if err := tester.RightClick(session.Title); err != nil {
						t.Fatal(err)
					}
					visible := slices.Contains(tester.Menu(), "Terminal hints")
					tester.CloseMenu()
					return visible
				}
				_, visible := tester.Find("Terminal hints")
				return visible
			}
			var channel ssh.Channel
			select {
			case channel = <-channels:
			case <-time.After(5 * time.Second):
				t.Fatal("missing SSH PTY channel")
			}
			writeOutput := func(text string, ready func() bool) {
				t.Helper()
				if _, err := io.WriteString(channel, text); err != nil {
					t.Fatal(err)
				}
				waitSSHState(t, a, ready)
				tester.Frame()
			}
			highlight := a.terminalHighlights[id]
			writeOutput("\x1b[33mWARN\x1b[0m first line\r\n", func() bool { return len(highlight.output.State().Logs) == 1 })
			if !tester.HasText("Log highlights") || !tester.HasText("WARN first line") {
				t.Fatalf("log match not visible: %v", tester.Texts())
			}
			toggleHints()
			if !tester.Focused("Compose command") {
				t.Fatal("composer did not receive keyboard focus")
			}
			command := "echo '部署就绪'"
			tester.Type(command)
			tester.Key(0, ui.KeyEnter)
			if !tester.HasText("Set up shell integration to run commands here.") || highlight.composer.Buffer.String() != command {
				t.Fatal("Enter at an unknown prompt should preserve the draft")
			}
			click("Copy command")
			if tester.Clipboard() != command {
				t.Fatalf("copied %q, want %q", tester.Clipboard(), command)
			}
			select {
			case line := <-received:
				t.Fatalf("unknown prompt received input %q", line)
			default:
			}

			writeOutput("\x1b]633;C\aHTTP 503 unavailable\r\n", func() bool {
				state := highlight.output.State()
				return state.Command.Running && len(state.Logs) == 2
			})
			if !tester.HasText("Command running…") || !tester.HasText("HTTP 503 unavailable") {
				t.Fatalf("missing live result or host rule match: %v", tester.Texts())
			}
			click("Log highlights")
			if !tester.HasText("WARN first line") {
				t.Fatal("expanded log history should include previous matches")
			}
			click("Log highlights")
			toggleHints()
			tester.Type("echo '部署")
			if !tester.HasText("Accept suggestion") || !tester.HasText("Waiting for the shell prompt.") {
				t.Fatal("missing suggestion or waiting message")
			}
			tester.Key(0, ui.KeyTab)
			if got := highlight.composer.Buffer.String(); got != command {
				t.Fatalf("Tab filled %q, want %q", got, command)
			}
			tester.Key(0, ui.KeyEnter)
			if highlight.composer.Buffer.String() != command {
				t.Fatal("Enter while the shell is running should preserve the draft")
			}
			writeOutput("\x1b]633;D;13\a", func() bool { return highlight.output.State().Command.Finished })
			if !tester.HasText("Exit code 13") || !tester.HasText("Waiting for the shell prompt.") {
				t.Fatalf("exit status must not imply a ready prompt: %v", tester.Texts())
			}

			writeOutput("\x1b]633;A\auser$ \x1b]633;B\a", func() bool { return highlight.output.State().AtPrompt })
			if platform == "android" {
				click("Run command")
			} else {
				tester.Key(0, ui.KeyEnter)
			}
			select {
			case line := <-received:
				if line != command+"\r" {
					t.Fatalf("PTY received %q, want a single %q", line, command+"\r")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("composer did not submit the command")
			}
			tester.Frame()
			focus := map[string]string{"desktop": "Terminal", "android": "Terminal input", "ios": "SSH terminal"}[platform]
			if tester.HasText("Run command") || !tester.Focused(focus) {
				t.Fatalf("focus did not return to %q", focus)
			}
			select {
			case line := <-received:
				t.Fatalf("composer submitted extra input %q", line)
			case <-time.After(30 * time.Millisecond):
			}

			toggleRendering := func() {
				t.Helper()
				if platform == "desktop" {
					clickWorkspaceNavigation(t, tester, a, "Settings")
				} else {
					click("Settings")
				}
				const label = "Enhanced terminal rendering"
				bounds, ok := tester.Find(label)
				if !ok {
					t.Fatal("settings do not show the terminal rendering switch")
				}
				tester.Scroll(float32(width-40), 390, 0, bounds.Y-390)
				click(label)
				if platform == "desktop" {
					click(session.Title)
				} else {
					click("Sessions")
				}
			}
			toggleHints()
			toggleRendering()
			writeOutput("\x1b]633;C\aERROR while disabled\r\n\x1b]633;D;4\a\x1b]633;A\a", func() bool {
				state := highlight.output.State()
				return state.AtPrompt && state.Command.ExitCode == 4
			})
			if hasHintsAction() {
				t.Fatal("the terminal hints action is still available while enhanced rendering is off")
			}
			for _, label := range []string{"Compose command", "Log highlights"} {
				if _, ok := tester.Find(label); ok {
					t.Fatalf("%q is visible while enhanced rendering is off", label)
				}
			}
			if len(highlight.output.State().Logs) != 0 || tester.HasText("Exit code 4") {
				t.Fatal("turning off enhanced rendering left log matching or command results active")
			}
			click(focus)
			tester.Type("echo plain")
			tester.Key(0, ui.KeyEnter)
			select {
			case line := <-received:
				if line != "echo plain\r" {
					t.Fatalf("PTY received %q from the plain terminal", line)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the plain terminal stopped accepting input")
			}

			toggleRendering()
			writeOutput("\x1b]633;C\aWARN after enabling\r\n\x1b]633;D;5\a", func() bool {
				state := highlight.output.State()
				return state.Command.ExitCode == 5 && len(state.Logs) == 1
			})
			if !hasHintsAction() || !tester.HasText("WARN after enabling") || !tester.HasText("Exit code 5") {
				t.Fatalf("enhanced rendering did not return to the live session: %v", tester.Texts())
			}

			// Some remote shells mark the prompt and input boundary without
			// reporting when a command starts. The input echo is not a log.
			writeOutput("\x1b]633;A\aWARN in prompt\r\nremote# \x1b]633;B\a", func() bool {
				return highlight.output.State().AtPrompt
			})
			writeOutput("printf 'WARN example\\n'\r\nWARN example\r\n", func() bool {
				state := highlight.output.State()
				return len(state.Logs) == 2 && state.Logs[1].Line == "WARN example"
			})
			if !tester.HasText("WARN example") {
				t.Fatal("the newest plain log was not highlighted below the terminal")
			}
		})
	}
}

func TestTerminalComposerLexers(t *testing.T) {
	for _, tc := range []struct {
		shell, command string
		want           []string
	}{
		{"bash", `echo "$HOME" | grep 'path'`, []string{`"$HOME"`, "'path'"}},
		{"powershell", `Get-Item -Path $env:TEMP | Where-Object { $_.Name -eq "a#b" } # comment`, []string{"Get-Item", "$env:TEMP", `"a#b"`, "# comment"}},
	} {
		a := New()
		a.Settings.Language = domain.LanguageEnglish
		highlight := a.newTerminalHighlight("test", "", "", false)
		highlight.shell, highlight.composerOpen = tc.shell, true
		ui.NewTester(func(c *ui.Context) {
			a.terminalHighlightView(c, "test", true, false, func(string) {})
		}, 540, 180)
		language := highlight.composer.Buffer.Language()
		if language == nil || language.Tokenizer == nil {
			t.Fatalf("%s has no syntax tokenizer", tc.shell)
		}
		tokens, _ := language.Tokenizer.Tokenize(tc.command, 0, nil)
		// The shell lexer may split a quoted interpolation across several
		// colored tokens, so compare the union of syntax-colored characters.
		var colored strings.Builder
		at := 0
		for _, token := range tokens {
			if token.Kind != 0 {
				colored.WriteString(tc.command[at:token.End])
			}
			at = token.End
		}
		for _, want := range tc.want {
			if !strings.Contains(colored.String(), want) {
				t.Errorf("%s tokens do not highlight %q: %q", tc.shell, want, colored.String())
			}
		}
	}
}
