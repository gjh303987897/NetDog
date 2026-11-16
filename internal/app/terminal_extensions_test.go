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
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	"netcatty/internal/plugins"
	"netcatty/internal/plugins/builtin"
	"netcatty/internal/testutil/sshtest"
	sftptransport "netcatty/internal/transport/sftp"
)

const markdownFixture = "# Deploy notes\n\nNative **Markdown** in the current terminal.\n\n- Review changes\n- Restart service\n\n| Service | Status |\n| --- | --- |\n| SSH | Ready |\n\n```sh\nsystemctl restart app\n```\n"
const ffmpegFixture = "ffmpeg version test\r\nInput #0, mov, from 'demo.mp4':\r\n  Duration: 00:02:00.00, start: 0.000000\r\nframe= 300 fps=30 q=23.0 size= 1024kB time=00:00:30.00 bitrate=279.6kbits/s speed=2.00x\r\n"

func defaultPluginApp(t *testing.T) *App {
	t.Helper()
	a := New()
	m, err := plugins.OpenWithDefaults(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.SetPlugins(m)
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

func TestMarkdownPreviewInsideSessionAndPluginLifecycle(t *testing.T) {
	a := defaultPluginApp(t)
	term := extensionTerminal(t, a, "one")
	if err := a.PreviewMarkdownText("one", "README.md", markdownFixture); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1180, 760)
	tt.Frame()
	for _, text := range []string{"markdown-preview", "Deploy notes", "Review changes", "Ready", "systemctl restart app"} {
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
	a.EnablePlugin(builtin.MarkdownID, false)
	if a.terminalExtensions["one"].Markdown != nil {
		t.Fatal("disable retained document")
	}
	if err := a.PreviewMarkdownText("one", "", "disabled"); err == nil {
		t.Fatal("disabled plugin executed")
	}
	a.EnablePlugin(builtin.MarkdownID, true)
	if err := a.PreviewMarkdownText("one", "", "enabled"); err != nil {
		t.Fatal(err)
	}
	a.StopPlugin(builtin.MarkdownID)
	if a.terminalExtensions["one"].MarkdownOpen {
		t.Fatal("stop left a visible preview")
	}
	if err := a.PreviewMarkdownText("deleted", "", "document"); err == nil {
		t.Fatal("deleted session was resurrected")
	}
}

func TestTerminalPluginToolbarOnlyShowsUsedPlugins(t *testing.T) {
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
			a := defaultPluginApp(t)
			a.Settings.Language = tc.language
			a.ApplyLanguage()
			term := extensionTerminal(t, a, "one")
			_, colors := a.appearance(false)
			tt := ui.NewTester(func(c *ui.Context) {
				a.sessionTerminal(c, colors, "one", true, tc.compact)
			}, 650, 850)
			tt.Frame()
			if _, ok := tt.Find(a.T("System resources")); !ok {
				t.Fatal("permanent system resources button missing")
			}
			for _, action := range []string{"Show FFmpeg progress", "Hide FFmpeg progress", "Show rendered Markdown", "Show original terminal"} {
				if _, ok := tt.Find(a.T(action)); ok {
					t.Fatalf("unused plugin exposed toolbar action %q", action)
				}
			}
			// Both the panel and the toolbar button appear through real WASM.
			raw, err := a.Plugins.Call(builtin.FFmpegID, "terminal.snapshot",
				map[string]any{"session": "one", "text": ffmpegFixture, "locale": a.Locale()}, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			a.extension("one").FFmpeg, err = decodeExtensionView(raw)
			if err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText("ffmpeg-log") {
				t.Fatal("progress panel did not appear")
			}
			if err := tt.Click(a.T("Hide FFmpeg progress")); err != nil {
				t.Fatal(err)
			}
			if !a.extension("one").FFmpegDismissed || tt.HasText("ffmpeg-log") {
				t.Fatal("toolbar did not hide the progress panel")
			}
			if err := tt.Click(a.T("Show FFmpeg progress")); err != nil {
				t.Fatal(err)
			}
			if a.extension("one").FFmpegDismissed || !tt.HasText("ffmpeg-log") {
				t.Fatal("toolbar did not restore the progress panel")
			}
			term.Feed([]byte("$ cat README.md\r\n# Document\r\n$ "))
			a.observeMarkdownSnapshot("one", term, term.History(), a.Plugins.DefaultEpoch(builtin.MarkdownID))
			tt.Frame()
			if !tt.HasText("Document") || !a.extension("one").MarkdownAuto {
				t.Fatal("cat did not open a rendered document")
			}
			history := term.History()
			for range 2 {
				if err := tt.Click(a.T("Show original terminal")); err != nil {
					t.Fatal(err)
				}
				if a.extension("one").MarkdownOpen || !a.extension("one").MarkdownAuto {
					t.Fatal("toolbar did not retain automatic preview in raw mode")
				}
				if err := tt.Click(a.T("Show rendered Markdown")); err != nil {
					t.Fatal(err)
				}
				if !a.extension("one").MarkdownOpen || !a.extension("one").MarkdownAuto || !tt.HasText("Document") {
					t.Fatal("toolbar did not return to the rendered document")
				}
			}
			if a.terminals["one"] != term || !bytes.Equal(term.History(), history) {
				t.Fatal("toggling plugin displays changed the terminal or history")
			}
			a.EnablePlugin(builtin.FFmpegID, false)
			a.EnablePlugin(builtin.MarkdownID, false)
			tt.Frame()
			if _, ok := tt.Find(a.T("System resources")); !ok {
				t.Fatal("disabling plugins removed native monitoring")
			}
			for _, action := range []string{"Show FFmpeg progress", "Hide FFmpeg progress", "Show rendered Markdown", "Show original terminal"} {
				if _, ok := tt.Find(a.T(action)); ok {
					t.Fatalf("disabled plugin retained toolbar action %q", action)
				}
			}
		})
	}
}

func TestManualMarkdownPreviewFromTabMenu(t *testing.T) {
	a := defaultPluginApp(t)
	term := extensionTerminal(t, a, "one")
	tt := ui.NewTester(a.View, 1180, 760)
	if err := tt.RightClick("Local Terminal"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Open Markdown"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.extension("one").MarkdownOpen || !tt.HasText("Markdown file path") {
		t.Fatal("tab menu did not open the manual Markdown panel")
	}
	if err := tt.Click("Show original terminal"); err != nil {
		t.Fatal(err)
	}
	if a.extension("one").MarkdownOpen || a.terminals["one"] != term {
		t.Fatal("closing manual preview affected the terminal")
	}
	if _, ok := tt.Find("Show rendered Markdown"); ok {
		t.Fatal("empty manual preview retained a toolbar button")
	}
}

func TestFFmpegObserverClosesTasksAndResetsHiddenState(t *testing.T) {
	a := defaultPluginApp(t)
	term := extensionTerminal(t, a, "one")
	a.watchTerminalExtensions("one", term)
	term.Feed([]byte(ffmpegFixture))
	waitTerminalExtension(t, a, func() bool { return a.extension("one").FFmpeg != nil })
	a.update(func() { a.extension("one").FFmpegDismissed = true })
	term.Feed([]byte("frame=400 fps=30 time=00:00:40.00 speed=2x\r\n"))
	waitTerminalExtension(t, a, func() bool {
		node := a.extension("one").FFmpeg
		return node != nil && node.Children[1].Value > 0.3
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
	tt.Frame()
	if tt.HasText("FFmpeg") || !tt.HasText("System resources") {
		t.Fatal("finished task left a plugin button or removed native monitoring")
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

func TestMarkdownCatObserverAndOriginalDisplay(t *testing.T) {
	a := defaultPluginApp(t)
	// Markdown works independently of the other terminal plugin.
	a.EnablePlugin(builtin.FFmpegID, false)
	term := extensionTerminal(t, a, "one")
	a.watchTerminalExtensions("one", term)
	a.Section = SectionSettings
	a.Active = "two"
	// Include a soft-wrapped long line and preserve the shell's raw history.
	content := "# Auto preview\n\n" + strings.Repeat("long Markdown line ", 12) + "\n\n- Ready\n"
	term.Feed([]byte("user@host:~$ cat \"Deploy notes.md\"\r\n" + strings.ReplaceAll(content, "\n", "\r\n") + "user@host:~$ "))
	waitTerminalExtension(t, a, func() bool {
		return a.extension("one").MarkdownAuto && a.extension("one").MarkdownOpen
	})
	a.stateMu.Lock()
	if a.Section != SectionSettings || a.Active != "two" || a.extension("one").Markdown.Text != content {
		t.Fatalf("observer changed focus or document: %+v", a.extension("one"))
	}
	if a.terminalExtensions["two"] != nil {
		t.Fatal("automatic document crossed session boundaries")
	}
	a.Section, a.Active = SectionHosts, "one"
	a.stateMu.Unlock()
	tt := ui.NewTester(a.View, 1180, 760)
	tt.Frame()
	if !tt.HasText("Auto preview") || tt.HasText("Markdown file path") {
		t.Fatal("automatic preview did not replace the terminal surface")
	}
	if err := tt.Click("Show original terminal"); err != nil {
		t.Fatal(err)
	}
	if a.extension("one").MarkdownOpen || a.terminals["one"] != term ||
		!bytes.Contains(term.History(), []byte("# Auto preview")) ||
		!bytes.Contains(term.History(), []byte(`cat "Deploy notes.md"`)) {
		t.Fatal("switching to original changed the session or terminal history")
	}
	if err := tt.Click("Show rendered Markdown"); err != nil {
		t.Fatal(err)
	}
	if !a.extension("one").MarkdownOpen || !tt.HasText("Auto preview") {
		t.Fatal("could not return to rendered document")
	}
	if err := tt.Click("Show original terminal"); err != nil {
		t.Fatal(err)
	}
	// Seeing the same completed cat again must respect the raw-mode choice.
	a.observeMarkdownSnapshot("one", term, term.History(), a.Plugins.DefaultEpoch(builtin.MarkdownID))
	a.stateMu.Lock()
	if a.extension("one").MarkdownOpen {
		t.Fatal("observer undid user's display choice")
	}
	a.stateMu.Unlock()
	term.Feed([]byte("cat second.md\r\n# Second document\r\nuser@host:~$ "))
	waitTerminalExtension(t, a, func() bool {
		return a.extension("one").MarkdownOpen && a.extension("one").MarkdownName == "second.md"
	})
	a.EnablePlugin(builtin.MarkdownID, false)
	tt.Frame()
	if a.extension("one").MarkdownOpen || a.extension("one").Markdown != nil {
		t.Fatal("disabled plugin retained its automatic view")
	}
	// The original terminal continues accepting output after rendering/disabling.
	term.Feed([]byte("echo alive\r\nalive\r\nuser@host:~$ "))
	if !bytes.Contains(term.History(), []byte("alive")) {
		t.Fatal("terminal stopped receiving output")
	}
}

func TestMarkdownCatRealLocalShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell integration test")
	}
	shell, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash unavailable")
	}
	a := defaultPluginApp(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Deploy notes.md"), []byte(markdownFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	options := a.terminalOptions("one")
	options.Dir = dir
	options.Env = append(options.Env, "PS1=netcatty-test$ ", "PROMPT_COMMAND=", "HISTFILE=/dev/null")
	options.Command = []string{shell, "--noprofile", "--norc", "-i"}
	term, err := terminal.New(options)
	if err != nil {
		t.Fatal(err)
	}
	a.terminals["one"] = term
	a.watchTerminalExtensions("one", term)
	waitTerminalExtension(t, a, func() bool { return bytes.Contains(term.History(), []byte("netcatty-test$ ")) })
	term.Send([]byte("cat 'Deploy notes.md'\r"))
	waitTerminalExtension(t, a, func() bool { return a.extension("one").MarkdownOpen })
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	if got := a.extension("one"); !got.MarkdownAuto || got.Markdown.Text != markdownFixture {
		t.Fatalf("real shell cat mismatch: %+v", got)
	}
}

func TestMarkdownLocalFilesBoundsAndCancellation(t *testing.T) {
	a := defaultPluginApp(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "README.md")
	if err := os.WriteFile(file, []byte(markdownFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	text, name, err := a.readMarkdownFile(context.Background(), true, "README.md", dir, nil, "", false)
	if err != nil || name != "README.md" || text != markdownFixture {
		t.Fatalf("local file: %s %s %v", text, name, err)
	}
	for _, data := range [][]byte{{0xff}, bytes.Repeat([]byte("x"), builtin.MaxText+1)} {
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
	for _, text := range []string{string([]byte{0xff}), strings.Repeat("x", builtin.MaxText+1)} {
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
	a.stateMu.Lock()
	a.openMarkdownFile("one", file)
	a.EnablePlugin(builtin.MarkdownID, false)
	a.stateMu.Unlock()
	waitTerminalExtension(t, a, func() bool { return !a.extension("one").Loading })
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	if a.extension("one").MarkdownOpen || a.extension("one").Markdown != nil {
		t.Fatal("stale file load reopened disabled preview")
	}
}

func TestMarkdownRemoteFileThroughJumpHost(t *testing.T) {
	a := defaultPluginApp(t)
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
	if extra.Error != "" || extra.Markdown == nil || extra.Markdown.Text != markdownFixture {
		t.Fatalf("remote Markdown through jump: %+v", extra)
	}
}

func TestTerminalOSCMarkdownAndFFmpegObserver(t *testing.T) {
	a := defaultPluginApp(t)
	term := extensionTerminal(t, a, "one")
	a.watchTerminalExtensions("one", term)
	term.Feed([]byte("\x1b]777;notify;netcatty.markdown;" + base64.StdEncoding.EncodeToString([]byte(markdownFixture)) + "\x07"))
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
	if node.Children[1].Value != 0.25 {
		t.Fatalf("terminal observer progress = %v", node.Children[1].Value)
	}
	term.Feed([]byte("\r\nPS D:\\st\\test> ffmpeg --version\r\nffmpeg version 9.0.2-full_build\r\nconfiguration: --enable-gpl\r\n"))
	waitTerminalExtension(t, a, func() bool { return a.extension("one").FFmpeg == nil })
	term.Feed([]byte(ffmpegFixture))
	waitTerminalExtension(t, a, func() bool { return a.extension("one").FFmpeg != nil })
	a.update(func() {
		a.EnablePlugin(builtin.FFmpegID, false)
		a.EnablePlugin(builtin.FFmpegID, true)
	})
	waitTerminalExtension(t, a, func() bool { return a.extension("one").FFmpeg != nil })
	a.stateMu.Lock()
	a.closeTerminal("one")
	a.stateMu.Unlock()
	if a.terminalExtensions["one"] != nil {
		t.Fatal("terminal close retained plugin state")
	}
}

func TestMarkdownBridgeAuthenticationAndContent(t *testing.T) {
	a := defaultPluginApp(t)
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

func TestDefaultPluginNativeManagement(t *testing.T) {
	a := defaultPluginApp(t)
	a.Section = SectionPlugins
	tt := ui.NewTester(a.View, 1000, 760)
	if !tt.HasText("ffmpeg-log") || !tt.HasText("markdown-preview") || !tt.HasText("Bundled WASM") {
		t.Fatal("default plugins missing from management page")
	}
	if err := tt.Click("Disable ffmpeg-log"); err != nil {
		t.Fatal(err)
	}
	if a.Plugins.DefaultActive(builtin.FFmpegID) {
		t.Fatal("disable switch did not stop default")
	}
	if err := tt.Click("Enable ffmpeg-log"); err != nil {
		t.Fatal(err)
	}
	if !a.Plugins.DefaultActive(builtin.FFmpegID) {
		t.Fatal("enable switch did not restart default")
	}
	if err := tt.Click("Delete markdown-preview"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Confirm delete"); err != nil {
		t.Fatal(err)
	}
	waitPluginUI(t, a)
	tt.Frame()
	if len(a.Plugins.List()) != 1 {
		t.Fatal("deleted default remained in list")
	}
	if err := tt.Click("Restore defaults"); err != nil {
		t.Fatal(err)
	}
	waitPluginUI(t, a)
	tt.Frame()
	if !a.Plugins.DefaultActive(builtin.MarkdownID) || !tt.HasText("markdown-preview") {
		t.Fatal("restore did not bring back default")
	}
}

func TestWriteDefaultPluginSnapshots(t *testing.T) {
	for _, tc := range []struct {
		name                                          string
		width, height                                 int
		management, narrow, chinese, split, automatic bool
		idle, ffmpegOnly, hidden                      bool
	}{
		{name: "default-plugins-dark.png", width: 1180, height: 760, management: true},
		{name: "default-plugins-zh-narrow.png", width: 860, height: 560, management: true, chinese: true},
		{name: "terminal-plugins-dark.png", width: 1180, height: 900},
		{name: "terminal-markdown-zh-narrow.png", width: 860, height: 560, narrow: true, chinese: true},
		{name: "terminal-markdown-split-dark.png", width: 1180, height: 760, split: true, narrow: true},
		{name: "terminal-markdown-cat-dark.png", width: 1180, height: 760, automatic: true, narrow: true},
		{name: "terminal-markdown-cat-zh-narrow.png", width: 860, height: 560, automatic: true, chinese: true, narrow: true},
		{name: "terminal-markdown-cat-split-dark.png", width: 1180, height: 760, automatic: true, split: true, narrow: true},
		{name: "terminal-plugins-idle-dark.png", width: 1180, height: 760, idle: true},
		{name: "terminal-plugins-idle-zh-narrow.png", width: 860, height: 560, idle: true, chinese: true},
		{name: "terminal-ffmpeg-dark.png", width: 1180, height: 760, ffmpegOnly: true},
		{name: "terminal-ffmpeg-hidden-dark.png", width: 1180, height: 760, ffmpegOnly: true, hidden: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := defaultPluginApp(t)
			a.Dark = true
			if tc.chinese {
				a.Settings.Language = domain.LanguageChinese
				a.ApplyLanguage()
			}
			if tc.management {
				a.Section = SectionPlugins
			} else {
				term := extensionTerminal(t, a, "one")
				term.Feed([]byte("$ ffmpeg -i demo.mp4 result.mp4\r\n"))
				if !tc.idle && !tc.ffmpegOnly {
					if err := a.PreviewMarkdownText("one", "README.md", markdownFixture); err != nil {
						t.Fatal(err)
					}
				}
				if tc.automatic {
					a.extension("one").MarkdownAuto = true
				}
				if tc.split {
					extensionTerminal(t, a, "two")
					a.splitTrees["one"] = &domain.Pane{
						Direction: domain.SplitVertical, Percent: 50,
						Children: []*domain.Pane{{SessionID: "one"}, {SessionID: "two"}},
					}
				}
				if !tc.narrow && !tc.idle {
					raw, err := a.Plugins.Call(builtin.FFmpegID, "terminal.snapshot",
						map[string]any{"session": "one", "text": ffmpegFixture, "locale": a.Locale()}, time.Second)
					if err != nil {
						t.Fatal(err)
					}
					a.extension("one").FFmpegDismissed = tc.hidden
					a.extension("one").FFmpeg, err = decodeExtensionView(raw)
					if err != nil {
						t.Fatal(err)
					}
				}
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
