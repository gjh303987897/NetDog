package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/terminaloutput"
	"netdog/internal/testutil/sshtest"
	sftptransport "netdog/internal/transport/sftp"
)

const markdownFixture = "# Deploy notes\n\nNative **Markdown** in the current terminal.\n\n- Review changes\n- Restart service\n\n| Service | Status |\n| --- | --- |\n| SSH | Ready |\n\n```sh\nsystemctl restart app\n```\n"
const ffmpegFixture = "ffmpeg version test\r\nInput #0, mov, from 'demo.mp4':\r\n  Duration: 00:02:00.00, start: 0.000000\r\nframe= 300 fps=30 q=23.0 size= 1024kB time=00:00:30.00 bitrate=279.6kbits/s speed=2.00x\r\n"

func terminalOutputApp(t *testing.T) *App {
	t.Helper()
	a := New()
	t.Cleanup(a.CloseAll)
	a.Sessions = []domain.Session{
		{ID: "one", Title: "Local Terminal", Local: true, Status: domain.SessionConnected},
		{ID: "two", Title: "Second Terminal", Local: true, Status: domain.SessionConnected},
	}
	a.Active = "one"
	return a
}

// A real terminal emulator without starting a shell or contacting a machine.
func extensionTerminal(t *testing.T, a *App, id string) *terminal.Terminal {
	t.Helper()
	conn, peer := net.Pipe()
	options := a.terminalOptions(id)
	options.Conn = conn
	term, err := terminal.New(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = peer.Close(); _ = term.Close() })
	a.terminals[id] = term
	return term
}

func waitTerminalExtension(t *testing.T, a *App, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		a.stateMu.Lock()
		ok := ready()
		a.stateMu.Unlock()
		if ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("terminal extension update did not arrive")
}

func TestMarkdownPreviewInsideSessionAndOutputSetting(t *testing.T) {
	a := terminalOutputApp(t)
	term := extensionTerminal(t, a, "one")
	if err := a.PreviewMarkdownText("one", "README.md", markdownFixture); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1180, 760)
	tt.Frame()
	for _, text := range []string{"Markdown", "Deploy notes", "Review changes", "Ready", "systemctl restart app"} {
		if !tt.HasText(text) {
			t.Fatalf("rendered document missing %q", text)
		}
	}
	if a.terminalExtensions["two"] != nil {
		t.Fatal("document crossed terminal sessions")
	}
	if err := tt.Click("Close preview"); err != nil {
		t.Fatal(err)
	}
	if a.terminalExtensions["one"].MarkdownOpen || a.terminals["one"] != term {
		t.Fatal("closing preview affected the terminal")
	}
	_ = a.SetTerminalOutputEnabled(false)
	if a.terminalExtensions["one"].Markdown != nil {
		t.Fatal("disable retained document")
	}
	if err := a.PreviewMarkdownText("one", "", "disabled"); err == nil {
		t.Fatal("disabled output still showed a Markdown preview")
	}
	_ = a.SetTerminalOutputEnabled(true)
	if err := a.PreviewMarkdownText("one", "", "enabled"); err != nil {
		t.Fatal(err)
	}
	_ = a.SetTerminalOutputEnabled(false)
	if a.terminalExtensions["one"].MarkdownOpen {
		t.Fatal("disabled formatting left a visible preview")
	}
	if err := a.PreviewMarkdownText("deleted", "", "document"); err == nil {
		t.Fatal("deleted session was resurrected")
	}
}

func TestTerminalOutputTabMenuOnlyShowsActivePanels(t *testing.T) {
	for _, tc := range []struct {
		name, language string
		compact        bool
	}{
		{"normal", domain.LanguageEnglish, false},
		{"split", domain.LanguageEnglish, true},
		{"chinese", domain.LanguageChinese, false},
		{"chinese split", domain.LanguageChinese, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := terminalOutputApp(t)
			a.Settings.Language = tc.language
			a.ApplyLanguage()
			extensionTerminal(t, a, "one")
			if tc.compact {
				a.Sessions[1].RootID = "one"
				root := &domain.Pane{SessionID: "one"}
				domain.SplitPaneToward(&root, "one", "two", domain.PaneRight)
				a.splitTrees["one"] = root
				extensionTerminal(t, a, "two")
			}
			tt := ui.NewTester(a.View, 1320, 850)
			checkMenu := func() {
				t.Helper()
				if err := tt.RightClick("Local Terminal"); err != nil {
					t.Fatal(err)
				}
				menu := tt.Menu()
				tt.CloseMenu()
				if !slices.Contains(menu, a.T("Open system resources")) {
					t.Fatal("native monitoring is missing from the tab menu")
				}
				for _, action := range []string{"Open Markdown", "Show FFmpeg progress", "Hide FFmpeg progress", "Show rendered Markdown", "Show original terminal"} {
					if slices.Contains(menu, a.T(action)) {
						t.Fatalf("inactive panel exposed menu action %q", action)
					}
				}
			}
			checkMenu()
			choose := func(action string) {
				t.Helper()
				chooseTabMenuItem(t, tt, "Local Terminal", a.T(action))
			}
			a.extension("one").FFmpeg = ffmpegTestProgress()
			tt.Frame()
			if !tt.HasText("FFmpeg") {
				t.Fatal("progress panel did not appear")
			}
			choose("Hide FFmpeg progress")
			if !a.extension("one").FFmpegDismissed || tt.HasText("FFmpeg") {
				t.Fatal("tab menu did not hide the progress panel")
			}
			choose("Show FFmpeg progress")
			if a.extension("one").FFmpegDismissed || !tt.HasText("FFmpeg") {
				t.Fatal("tab menu did not restore the progress panel")
			}
			_ = a.SetTerminalOutputEnabled(false)
			tt.Frame()
			checkMenu()
		})
	}
}

func TestFFmpegObserverClosesTasksAndResetsHiddenState(t *testing.T) {
	a := terminalOutputApp(t)
	term := extensionTerminal(t, a, "one")
	a.watchTerminalExtensions("one", term)
	term.Feed([]byte(ffmpegFixture))
	waitTerminalExtension(t, a, func() bool { return a.extension("one").FFmpeg != nil })
	a.update(func() { a.extension("one").FFmpegDismissed = true })
	term.Feed([]byte("frame=400 fps=30 time=00:00:40.00 speed=2x\r\n"))
	waitTerminalExtension(t, a, func() bool {
		node := a.extension("one").FFmpeg
		return node != nil && node.Fraction() > 0.3
	})
	a.stateMu.Lock()
	hidden := a.extension("one").FFmpegDismissed
	a.stateMu.Unlock()
	if !hidden {
		t.Fatal("progress updates undid manual hiding")
	}
	term.Feed([]byte("[out#0/mp4 @ 0x1234] video:123kB audio:1kB muxing overhead: 0.1%\r\n$ "))
	waitTerminalExtension(t, a, func() bool {
		return a.extension("one").FFmpeg == nil && !a.extension("one").FFmpegDismissed
	})
	tt := ui.NewTester(a.View, 1180, 760)
	if err := tt.RightClick("Local Terminal"); err != nil {
		t.Fatal(err)
	}
	menu := tt.Menu()
	tt.CloseMenu()
	if tt.HasText("FFmpeg") || slices.Contains(menu, a.T("Show FFmpeg progress")) ||
		slices.Contains(menu, a.T("Hide FFmpeg progress")) {
		t.Fatal("finished task left its progress panel or tab menu action")
	}
	term.Feed([]byte(ffmpegFixture))
	waitTerminalExtension(t, a, func() bool {
		return a.extension("one").FFmpeg != nil && !a.extension("one").FFmpegDismissed
	})
	term.Feed([]byte("Conversion failed!\r\n$ "))
	waitTerminalExtension(t, a, func() bool { return a.extension("one").FFmpeg == nil })
	if !bytes.Contains(term.History(), []byte("Conversion failed!")) {
		t.Fatal("closing progress removed the original error output")
	}
}

func TestMarkdownCatKeepsRawTerminalOutput(t *testing.T) {
	a := terminalOutputApp(t)
	term := extensionTerminal(t, a, "one")
	a.watchTerminalExtensions("one", term)
	term.Feed([]byte(ffmpegFixture))
	waitTerminalExtension(t, a, func() bool { return a.extension("one").FFmpeg != nil })

	// Wait for the observer to process the snapshot containing the completed cat.
	term.Feed([]byte("Conversion failed!\r\nuser@host:~$ cat \"Deploy notes.md\"\r\n# Plain document\r\n\r\n**Raw Markdown**\r\nuser@host:~$ "))
	waitTerminalExtension(t, a, func() bool { return a.extension("one").FFmpeg == nil })

	tt := ui.NewTester(a.View, 1180, 760)
	if _, found := tt.Find("Terminal"); !found || a.terminals["one"] != term {
		t.Fatal("cat replaced the terminal")
	}
	if a.extension("one").MarkdownOpen || a.extension("one").Markdown != nil || tt.HasText("Plain document") {
		t.Fatal("cat opened a Markdown preview")
	}
	if !bytes.Contains(term.History(), []byte("# Plain document")) ||
		!bytes.Contains(term.History(), []byte("**Raw Markdown**")) {
		t.Fatal("cat output lost Markdown syntax")
	}
}

func TestMarkdownLocalFilesBoundsAndCancellation(t *testing.T) {
	a := terminalOutputApp(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "README.md")
	if err := os.WriteFile(file, []byte(markdownFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	text, name, err := a.readMarkdownFile(context.Background(), true, "README.md", dir, nil, "", false)
	if err != nil || name != "README.md" || text != markdownFixture {
		t.Fatalf("local file: %s %s %v", text, name, err)
	}
	for _, data := range [][]byte{{0xff}, bytes.Repeat([]byte("x"), maxMarkdownPreview+1)} {
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := a.readMarkdownFile(context.Background(), true, file, "", nil, "", false); err == nil {
			t.Fatal("invalid document accepted")
		}
	}
	if _, _, err := a.readMarkdownFile(context.Background(), true, dir, "", nil, "", false); err == nil {
		t.Fatal("directory accepted")
	}
	for _, text := range []string{string([]byte{0xff}), strings.Repeat("x", maxMarkdownPreview+1)} {
		if err := a.PreviewMarkdownText("one", "", text); err == nil {
			t.Fatal("invalid direct document accepted")
		}
	}
	if err := os.WriteFile(file, []byte(markdownFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	a.OpenMarkdownFile("one", file)
	waitTerminalExtension(t, a, func() bool { return !a.extension("one").Loading })
	if a.extension("one").Markdown == nil || a.extension("one").Error != "" {
		t.Fatal("async local preview failed")
	}
	// The UI action and completion callback share the state lock. Disabling
	// before a queued completion applies must keep its preview closed.
	a.update(func() { a.openMarkdownFile("one", file) })
	_ = a.SetTerminalOutputEnabled(false)
	waitTerminalExtension(t, a, func() bool { return !a.extension("one").Loading })
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	if a.extension("one").MarkdownOpen || a.extension("one").Markdown != nil {
		t.Fatal("stale file load reopened disabled preview")
	}
}

func TestMarkdownRemoteFileThroughJumpHost(t *testing.T) {
	a := terminalOutputApp(t)
	target := sshtest.Start(t, "device-md", nil)
	address := net.JoinHostPort(target.Host.Hostname, strconv.Itoa(target.Host.Port))
	jump := sshtest.Start(t, "jump-md", map[string]string{"device.internal:22": address})
	host := target.Host
	host.Hostname, host.Port, host.JumpHostID = "device.internal", 22, jump.Host.ID
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := sftptransport.DialRouteWithApproval(ctx, []domain.Host{jump.Host, host}, "", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Write("/README.md", []byte(markdownFixture)); err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
	a.Hosts = []domain.Host{jump.Host, host}
	a.Sessions[0].Local, a.Sessions[0].HostID = false, host.ID
	a.Settings.VerifyHostKeys = false
	a.OpenMarkdownFile("one", "/README.md")
	waitTerminalExtension(t, a, func() bool { return !a.extension("one").Loading })
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	extra := a.extension("one")
	if extra.Error != "" || extra.Markdown == nil || *extra.Markdown != markdownFixture {
		t.Fatalf("remote Markdown through jump: %+v", extra)
	}
}

func TestTerminalOSCMarkdownAndFFmpegObserver(t *testing.T) {
	a := terminalOutputApp(t)
	term := extensionTerminal(t, a, "one")
	a.watchTerminalExtensions("one", term)
	term.Feed([]byte("\x1b]777;notify;netdog.markdown;" + base64.StdEncoding.EncodeToString([]byte(markdownFixture)) + "\x07"))
	waitTerminalExtension(t, a, func() bool {
		return a.extension("one").Markdown != nil
	})
	term.Feed([]byte(ffmpegFixture))
	waitTerminalExtension(t, a, func() bool {
		return a.extension("one").FFmpeg != nil
	})
	a.stateMu.Lock()
	node := a.extension("one").FFmpeg
	a.stateMu.Unlock()
	if node.Fraction() != 0.25 {
		t.Fatalf("terminal observer progress = %v", node.Fraction())
	}
	term.Feed([]byte("\r\nPS D:\\st\\test> ffmpeg --version\r\nffmpeg version 9.0.2-full_build\r\nconfiguration: --enable-gpl\r\n"))
	waitTerminalExtension(t, a, func() bool { return a.extension("one").FFmpeg == nil })
	term.Feed([]byte(ffmpegFixture))
	waitTerminalExtension(t, a, func() bool { return a.extension("one").FFmpeg != nil })
	_ = a.SetTerminalOutputEnabled(false)
	_ = a.SetTerminalOutputEnabled(true)
	term.Feed([]byte(ffmpegFixture))
	waitTerminalExtension(t, a, func() bool { return a.extension("one").FFmpeg != nil })
	a.stateMu.Lock()
	a.releaseSession("one")
	a.stateMu.Unlock()
	if a.terminalExtensions["one"] != nil {
		t.Fatal("terminal close retained formatted output state")
	}
}

func TestMarkdownBridgeAuthenticationAndContent(t *testing.T) {
	a := terminalOutputApp(t)
	dir := t.TempDir()
	if err := a.StartBridge(dir); err != nil {
		t.Fatal(err)
	}
	defer a.StopBridge()
	raw, err := os.ReadFile(filepath.Join(dir, "bridge.json"))
	if err != nil {
		t.Fatal(err)
	}
	var target struct {
		Address string `json:"address"`
		Token   string `json:"token"`
	}
	if err := json.Unmarshal(raw, &target); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		token, session string
		want           int
	}{
		{"", "one", http.StatusUnauthorized},
		{target.Token, "one", http.StatusOK},
		{target.Token, "deleted", http.StatusBadRequest},
	} {
		body, _ := json.Marshal(map[string]string{"session": tc.session, "name": "README.md", "text": markdownFixture})
		req, _ := http.NewRequest(http.MethodPost, "http://"+target.Address+"/terminal/markdown", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tc.token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Fatalf("status=%d want=%d", resp.StatusCode, tc.want)
		}
	}
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	if a.extension("one").Markdown == nil || a.terminalExtensions["deleted"] != nil {
		t.Fatal("bridge did not target existing session")
	}
}

func TestWriteTerminalOutputSnapshots(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		width, height            int
		narrow, chinese, split   bool
		idle, ffmpegOnly, hidden bool
	}{
		{name: "terminal-output-dark.png", width: 1180, height: 900},
		{name: "terminal-markdown-zh-narrow.png", width: 860, height: 560, narrow: true, chinese: true},
		{name: "terminal-markdown-split-dark.png", width: 1180, height: 760, split: true, narrow: true},
		{name: "terminal-output-idle-dark.png", width: 1180, height: 760, idle: true},
		{name: "terminal-output-idle-zh-narrow.png", width: 860, height: 560, idle: true, chinese: true},
		{name: "terminal-ffmpeg-dark.png", width: 1180, height: 760, ffmpegOnly: true},
		{name: "terminal-ffmpeg-hidden-dark.png", width: 1180, height: 760, ffmpegOnly: true, hidden: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := terminalOutputApp(t)
			a.Dark = true
			if tc.chinese {
				a.Settings.Language = domain.LanguageChinese
				a.ApplyLanguage()
			}
			term := extensionTerminal(t, a, "one")
			term.Feed([]byte("$ ffmpeg -i demo.mp4 result.mp4\r\n"))
			if !tc.idle && !tc.ffmpegOnly {
				if err := a.PreviewMarkdownText("one", "README.md", markdownFixture); err != nil {
					t.Fatal(err)
				}
			}
			if tc.split {
				extensionTerminal(t, a, "two")
				a.splitTrees["one"] = &domain.Pane{
					Direction: domain.SplitVertical, Percent: 50,
					Children: []*domain.Pane{{SessionID: "one"}, {SessionID: "two"}},
				}
			}
			if !tc.narrow && !tc.idle {
				a.extension("one").FFmpegDismissed = tc.hidden
				a.extension("one").FFmpeg = ffmpegTestProgress()
			}
			tt := ui.NewTesterWith(a.View, tc.width, tc.height, ui.TesterOptions{Dark: true})
			tt.Frame()
			tt.Frame()
			file, err := os.Create(filepath.Join("testdata", tc.name))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if err := png.Encode(file, tt.Image()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func ffmpegTestProgress() *terminaloutput.FFmpegState {
	var state terminaloutput.FFmpegState
	state.Observe(ffmpegFixture)
	return &state
}

func TestTerminalOutputShortcutRestoresFocusedPane(t *testing.T) {
	a := terminalOutputApp(t)
	a.WindowOptions("linux")
	first := extensionTerminal(t, a, "one")
	extensionTerminal(t, a, "two")
	a.Sessions[1].RootID = "one"
	root := &domain.Pane{SessionID: "one"}
	domain.SplitPaneToward(&root, "one", "two", domain.PaneRight)
	a.splitTrees["one"] = root
	if err := a.PreviewMarkdownText("two", "two.md", "# Second output"); err != nil {
		t.Fatal(err)
	}
	a.extension("one").FFmpeg = ffmpegTestProgress()
	a.requestPaneFocus("one")
	tt := ui.NewTester(a.View, 1320, 850)
	binding := a.shortcuts()[domain.ShortcutTerminalOutput]
	pressShortcut(tt, binding)
	if tt.HasText("FFmpeg") || !tt.HasText("Second output") ||
		!tt.Focused("Terminal") || a.terminals["one"] != first {
		t.Fatal("shortcut did not restore the focused pane's original terminal")
	}
	mods, key := shortcutKey(binding)
	tt.KeyRepeat(mods, key)
	if tt.HasText("FFmpeg") {
		t.Fatal("holding the shortcut reopened formatted output")
	}
	pressShortcut(tt, binding)
	if !tt.HasText("FFmpeg") || !tt.HasText("Second output") {
		t.Fatal("the same shortcut did not restore formatted output")
	}
}

func TestTypingOverFormattedResultUsesTheLiveTerminal(t *testing.T) {
	a, conn := testFileManagerApp(t, t.TempDir())
	id := a.Active
	a.extension(id).FFmpeg = ffmpegTestProgress()
	a.requestPaneFocus(id)
	tt := ui.NewTester(a.View, 1180, 760)
	if !tt.HasText("FFmpeg") || !tt.Focused("Terminal") {
		t.Fatal("formatted view did not preserve keyboard focus")
	}
	tt.Type("q")
	if tt.HasText("FFmpeg") || !tt.Focused("Terminal") {
		t.Fatal("typing did not return to the original terminal")
	}
	waitShortcutInput(t, conn, "q")
}
