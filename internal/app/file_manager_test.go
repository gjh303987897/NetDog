package app

import (
	"context"
	"fmt"
	"image/png"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	terminal "github.com/egoist/mygo/netdogterm"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	"netdog/internal/domain"
	"netdog/internal/filemanager"
	"netdog/internal/testutil/sshtest"
	sftptransport "netdog/internal/transport/sftp"
)

type fileManagerTestConn struct {
	reader *io.PipeReader
	writer *io.PipeWriter
	mu     sync.Mutex
	sent   string
}

func (p *fileManagerTestConn) Read(b []byte) (int, error) { return p.reader.Read(b) }
func (p *fileManagerTestConn) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent += string(b)
	return len(b), nil
}
func (p *fileManagerTestConn) Close() error {
	_ = p.writer.Close()
	return p.reader.Close()
}
func testFileManagerApp(t *testing.T, directory string) (*App, *fileManagerTestConn) {
	t.Helper()
	a := New()
	a.Sessions = []domain.Session{{ID: "local-files", Title: "Local files", Local: true, Status: domain.SessionConnected}}
	a.Active = "local-files"
	reader, writer := io.Pipe()
	conn := &fileManagerTestConn{reader: reader, writer: writer}
	options := a.terminalOptions(a.Active)
	options.Conn = conn
	term, err := terminal.New(options)
	if err != nil {
		t.Fatal(err)
	}
	a.terminals[a.Active] = term
	t.Cleanup(a.CloseAll)
	go func() {
		uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(directory)}).String()
		_, _ = writer.Write([]byte("\x1b]7;" + uri + "\aoriginal shell history\r\n"))
	}()
	deadline := time.Now().Add(3 * time.Second)
	for term.Dir() != directory && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if term.Dir() != directory {
		t.Fatal("test terminal did not receive its working directory")
	}
	return a, conn
}
func waitManager(t *testing.T, a *App, id string) *fileManagerPane {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		a.stateMu.Lock()
		pane := a.fileManagers[id]
		a.stateMu.Unlock()
		if pane != nil {
			state := pane.session.Snapshot()
			if !state.Busy && state.Path != "" {
				return pane
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("file manager did not become ready")
	return nil
}

func TestFileManagerShortcutPreservesShellAndFocus(t *testing.T) {
	for _, platform := range []string{"linux", "windows", "darwin"} {
		t.Run(platform, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("# notes"), 0o600); err != nil {
				t.Fatal(err)
			}
			a, conn := testFileManagerApp(t, dir)
			a.WindowOptions(platform)
			id, original := a.Active, a.terminals[a.Active]
			tt := ui.NewTester(a.View, 1180, 760)
			tt.Frame()
			tt.Key(a.sidebarShortcutModifiers(), ui.KeyE)
			pane := waitManager(t, a, id)
			tt.Frame()
			if _, ok := tt.Find("File manager"); !ok {
				t.Fatal("file manager is not visible")
			}
			tt.KeyRepeat(a.sidebarShortcutModifiers(), ui.KeyE)
			if a.fileManagers[id] != pane {
				t.Fatal("key repeat closed the file manager")
			}
			if err := a.SetLanguage(domain.LanguageChinese); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			deadline := time.Now().Add(3 * time.Second)
			for !strings.Contains(pane.terminal.Text(), "文件管理器") && time.Now().Before(deadline) {
				time.Sleep(5 * time.Millisecond)
				tt.Frame()
			}
			if !strings.Contains(pane.terminal.Text(), "文件管理器") || a.fileManagers[id] != pane {
				t.Fatal("language switch did not update the existing file manager")
			}
			tt.Key(a.sidebarShortcutModifiers(), ui.KeyE)
			tt.Frame()
			if a.terminals[id] != original || !strings.Contains(original.Text(), "original shell history") {
				t.Fatal("file manager replaced or cleared the shell")
			}
			if !tt.Focused("Terminal") {
				t.Fatal("shell input focus was not restored")
			}
			tt.Type("shell-input")
			waitShortcutInput(t, conn, "shell-input")
		})
	}
}

func TestSSHFileManagerTabMenuAndShortcutSharePane(t *testing.T) {
	server := sshtest.Start(t, "sftp-menu", nil)
	a := New()
	t.Cleanup(a.CloseAll)
	a.Hosts = []domain.Host{server.Host}
	a.Settings.VerifyHostKeys = false
	a.Settings.FileManagerMode = domain.FileManagerGraphical
	binding := domain.Shortcut{Key: "F8"}
	a.Settings.Shortcuts = map[domain.ShortcutAction]domain.Shortcut{domain.ShortcutFileManager: binding}
	a.OpenHost(server.Host)
	id := a.Active
	waitSSHState(t, a, func() bool { return a.canOpenFileManager(id) })

	tt := ui.NewTester(a.View, 1320, 820)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	checkWorkspace := func(wantFiles bool) {
		t.Helper()
		tt.Frame()
		_, filesVisible := tt.Find("File manager pane")
		_, shellVisible := tt.Find("Terminal")
		if filesVisible != wantFiles || !shellVisible || a.sftpOpen {
			t.Fatalf("expected terminal workspace with files visible=%t, got files=%t, shell=%t, separate SFTP=%t",
				wantFiles, filesVisible, shellVisible, a.sftpOpen)
		}
		if _, ok := tt.Find("SFTP"); ok {
			t.Fatal("desktop terminal still shows a dedicated SFTP button")
		}
	}

	chooseTabMenuItem(t, tt, server.Host.Label, "Open file manager")
	checkWorkspace(true)
	waitManager(t, a, id)
	pressShortcut(tt, binding)
	checkWorkspace(false)

	pressShortcut(tt, binding)
	checkWorkspace(true)
	chooseTabMenuItem(t, tt, server.Host.Label, "Close file manager")
	checkWorkspace(false)
}

func TestFileManagerMenuAndQuit(t *testing.T) {
	a, _ := testFileManagerApp(t, t.TempDir())
	tt := ui.NewTester(a.View, 1180, 760)
	tt.Frame()
	if err := tt.RightClick("Local files"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Open file manager"); err != nil {
		t.Fatal(err)
	}
	pane := waitManager(t, a, a.Active)
	tt.Frame()
	tt.Type("q")
	select {
	case <-pane.session.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("q did not close the file manager")
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		a.stateMu.Lock()
		closed := len(a.fileManagers) == 0
		a.stateMu.Unlock()
		if closed {
			tt.Frame()
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("closed file manager was not detached")
}

func TestFileManagerUsesConnectedJumpTargetAfterVaultEdit(t *testing.T) {
	const directory = "/Project 文件 #100%"
	const document = directory + "/final-target.md"
	target := sshtest.StartWithTerminal(t, "file-target", nil, func(_ string, channel ssh.Channel) uint32 {
		report := (&url.URL{Scheme: "file", Host: "target", Path: directory}).String()
		_, _ = io.WriteString(channel, "\x1b]7;"+report+"\x1b\\")
		_, _ = io.Copy(io.Discard, channel)
		return 0
	})
	jump := sshtest.Start(t, "file-jump", map[string]string{
		"files.internal:22": net.JoinHostPort(target.Host.Hostname, strconv.Itoa(target.Host.Port)),
	})
	host := target.Host
	host.Hostname, host.Port, host.JumpHostID = "files.internal", 22, jump.Host.ID
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := sftptransport.DialRouteWithApproval(ctx, []domain.Host{jump.Host, host}, "", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Mkdir(directory); err != nil {
		t.Fatal(err)
	}
	if err := client.Write(document, []byte("# Final target\n\nRemote Markdown.")); err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
	for _, platform := range []string{"linux", "android", "ios"} {
		t.Run(platform, func(t *testing.T) {
			a := New()
			width := 1180
			if platform != "linux" {
				a.MobileWindowOptions(platform)
				a.mobile.page = mobileSessions
				width = 360
			}
			a.Settings.VerifyHostKeys = false
			a.Settings.TerminalEnhancementsDisabled = true
			a.Hosts = []domain.Host{jump.Host, host}
			a.OpenHost(host)
			id := a.Active
			t.Cleanup(a.CloseAll)
			waitSSHState(t, a, func() bool {
				return a.sessionConns[id] != nil && a.terminalHighlights[id].output.Dir() == directory
			})
			// Editing the vault to a different server must not redirect this tab.
			changed := host
			changed.Hostname, changed.Port = "127.0.0.1", 1
			a.Hosts = []domain.Host{jump.Host, changed}
			tt := ui.NewTester(a.View, width, 760)
			if a.mobile != nil {
				if err := tt.Click("SFTP"); err != nil {
					t.Fatal(err)
				}
			} else {
				a.openFileManager(id)
			}
			pane := waitManager(t, a, id)
			state := pane.session.Snapshot()
			if state.Path != directory || len(state.Entries) != 1 || state.Entries[0].Path != document {
				t.Fatalf("file manager did not inherit the final target's shell directory: %+v", state)
			}
			if a.mobile != nil {
				tt.Frame()
				actions, actionsOK := tt.AccessByRole(ui.RoleMenuButton, a.T("File actions"))
				transfers, transfersOK := tt.AccessByRole(ui.RoleButton, a.T("Transfers"))
				preview, previewOK := tt.AccessByRole(ui.RoleButton, a.T("Show preview"))
				if !actionsOK || !transfersOK || !previewOK || actions.Bounds.Y != preview.Bounds.Y ||
					transfers.Bounds.Y != preview.Bounds.Y || preview.Bounds.X+preview.Bounds.W > float32(width) {
					t.Fatalf("mobile file toolbar did not fit together in %d DIPs: %v / %v / %v",
						width, actions.Bounds, transfers.Bounds, preview.Bounds)
				}
				if err := tt.Click(a.T("File actions")); err != nil {
					t.Fatal(err)
				}
				if !slices.Contains(tt.Menu(), a.T("Open")) {
					t.Fatal("file actions did not offer to open the selected file")
				}
				tt.Key(0, ui.KeyEscape)
			}
			checkPreview := func() {
				t.Helper()
				showFilePreview(t, tt, pane)
				preview := waitFilePreview(t, tt, pane, filemanager.PreviewMarkdown)
				if preview.Path != document || !tt.HasText("Final target") || !tt.HasText("Remote Markdown.") {
					t.Fatal("native preview did not read Markdown from the connected final target")
				}
			}
			checkPreview()
			if err := a.SetFilePreviewEnabled(false); err != nil {
				t.Fatal(err)
			}
			waitFilePreviewDisabled(t, pane)
			if err := a.SetFilePreviewEnabled(true); err != nil {
				t.Fatal(err)
			}
			checkPreview()
			a.CloseSession(id)
			select {
			case <-pane.session.Done():
			case <-time.After(3 * time.Second):
				t.Fatal("closing the tab left the file connection running")
			}
		})
	}
}

func TestFileManagerUnsupportedTransportAndSplitTarget(t *testing.T) {
	a := New()
	a.Sessions = []domain.Session{{ID: "serial", Status: domain.SessionConnected}}
	if a.canOpenFileManager("serial") {
		t.Fatal("serial session was treated as a filesystem")
	}
	a.Sessions = append(a.Sessions, domain.Session{ID: "root"}, domain.Session{ID: "child", RootID: "root"})
	a.Active = "child"
	if a.tabPaneTarget("root") != "child" {
		t.Fatal("tab menu ignored the focused split pane")
	}
}

func TestFileManagerSnapshots(t *testing.T) {
	for _, language := range []string{domain.LanguageEnglish, domain.LanguageChinese} {
		dir := t.TempDir()
		_ = os.Mkdir(filepath.Join(dir, "projects"), 0o755)
		_ = os.WriteFile(filepath.Join(dir, "README.md"), []byte("# NetDog\n\nA terminal file manager.\n\nLocal files and SSH / SFTP.\n"), 0o600)
		_ = os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("Tasks\n- Browse files\n- Connect through a jump host\n"), 0o600)
		a, _ := testFileManagerApp(t, dir)
		a.Settings.Language = language
		a.ApplyLanguage()
		a.Dark = language == domain.LanguageEnglish
		a.openFileManager(a.Active)
		pane := waitManager(t, a, a.Active)
		tt := ui.NewTesterWith(a.View, 1180, 760, ui.TesterOptions{Dark: a.Dark})
		tt.Type("G ")
		deadline := time.Now().Add(3 * time.Second)
		for pane.session.Snapshot().Cursor != 2 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if state := pane.session.Snapshot(); state.Cursor != 2 || len(state.Selected) != 1 {
			t.Fatal("file list did not retain its highlighted and selected Markdown entry")
		}
		for range 3 {
			tt.Frame()
			time.Sleep(10 * time.Millisecond)
		}
		name := fmt.Sprintf("testdata/file-manager-%s.png", language)
		file, err := os.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, tt.Image()); err != nil {
			t.Fatal(err)
		}
		_ = file.Close()
	}
}
