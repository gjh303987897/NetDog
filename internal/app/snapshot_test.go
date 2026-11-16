package app

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/ai"
	"netcatty/internal/domain"
	"netcatty/internal/plugins"
	"netcatty/internal/transport/sftp"
)

func TestWriteSnapshots(t *testing.T) {
	dir := filepath.Join("testdata")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		empty     bool
		dark      bool
		open      bool
		scrolled  bool
		section   Section
		sftp      bool
		editor    bool
		jumpHost  bool
		keyEdit   bool
		portEdit  bool
		transfer  bool
		ai        bool
		plugins   bool
		wasm      bool
		preview   bool
		list      bool
		filtered  bool
		split     bool
		monitor   bool
		titleBar  string
		bar       ui.TitleBar
		tabs      int
		hoverTabs bool
		hideNav   bool
		width     int
		height    int
		language  string
	}{
		{name: "shell-light.png"},
		{name: "shell-dark.png", dark: true},
		{name: "first-launch-light.png", empty: true},
		{name: "first-launch-dark.png", empty: true, dark: true},
		{name: "first-launch-zh-light.png", empty: true, language: domain.LanguageChinese},
		{name: "first-launch-zh-dark.png", empty: true, dark: true, language: domain.LanguageChinese},
		{name: "sidebar-hidden-zh-light.png", empty: true, hideNav: true, language: domain.LanguageChinese},
		{name: "settings-zh-narrow.png", section: SectionSettings, language: domain.LanguageChinese, width: 860, height: 560},
		{name: "plugins-zh-dark.png", section: SectionPlugins, language: domain.LanguageChinese, dark: true, wasm: true, list: true},
		{name: "session-dark.png", dark: true, open: true},
		{name: "settings-light.png", section: SectionSettings},
		{name: "settings-with-terminal-light.png", section: SectionSettings, open: true},
		{name: "settings-with-terminal-dark.png", dark: true, section: SectionSettings, open: true},
		{name: "settings-scrolled-light.png", section: SectionSettings, scrolled: true},
		{name: "settings-scrolled-dark.png", dark: true, section: SectionSettings, open: true, scrolled: true},
		{name: "titlebar-macos-light.png", titleBar: "darwin", bar: ui.TitleBar{Height: 38, Left: 80, Bottom: 38}, tabs: 2, section: SectionSettings},
		{name: "titlebar-macos-empty-dark.png", titleBar: "darwin", bar: ui.TitleBar{Height: 38, Left: 80, Bottom: 38}, dark: true},
		{name: "titlebar-windows-dark.png", titleBar: "windows", bar: ui.TitleBar{Height: 44, Right: 138, Bottom: 44}, tabs: 2, dark: true, section: SectionPlugins},
		{name: "titlebar-windows-empty-dark.png", titleBar: "windows", bar: ui.TitleBar{Height: 44, Right: 138, Bottom: 44}, dark: true},
		{name: "titlebar-linux-light.png", titleBar: "linux", bar: ui.TitleBar{Height: 48, Left: 120, Bottom: 48}, tabs: 2, section: SectionSettings},
		{name: "titlebar-linux-split-dark.png", titleBar: "linux", bar: ui.TitleBar{Height: 48, Left: 40, Right: 120, Bottom: 48}, tabs: 2, dark: true},
		{name: "titlebar-overflow-dark.png", titleBar: "windows", bar: ui.TitleBar{Height: 44, Right: 138}, tabs: 20, width: 860, dark: true},
		{name: "titlebar-overflow-hover-dark.png", titleBar: "windows", bar: ui.TitleBar{Height: 44, Right: 138}, tabs: 20, width: 860, dark: true, hoverTabs: true},
		{name: "sftp-dark.png", dark: true, sftp: true},
		{name: "ports-dark.png", dark: true, section: SectionPorts},
		{name: "host-editor-light.png", editor: true},
		{name: "host-editor-jump-zh-dark.png", editor: true, jumpHost: true, dark: true, language: domain.LanguageChinese},
		{name: "key-editor-dark.png", dark: true, section: SectionKeychain, keyEdit: true},
		{name: "port-editor-dark.png", dark: true, section: SectionPorts, portEdit: true},
		{name: "sftp-transfers-dark.png", dark: true, sftp: true, transfer: true},
		{name: "ai-panel-dark.png", dark: true, ai: true},
		{name: "plugins-dark.png", dark: true, section: SectionPlugins, plugins: true},
		{name: "plugins-wasm-dark.png", dark: true, section: SectionPlugins, wasm: true},
		{name: "plugin-install-light.png", section: SectionPlugins, wasm: true, preview: true},
		{name: "plugins-list-dark.png", dark: true, section: SectionPlugins, wasm: true, list: true},
		{name: "plugins-list-light.png", section: SectionPlugins, wasm: true, list: true},
		{name: "plugins-empty-light.png", section: SectionPlugins},
		{name: "plugins-filtered-dark.png", dark: true, section: SectionPlugins, wasm: true, list: true, filtered: true},
		{name: "split-dark.png", dark: true, split: true},
		{name: "monitor-dark.png", dark: true, monitor: true},
	} {
		app := newTestApp()
		if tc.empty {
			app = New()
		}
		if tc.language != "" {
			app.Settings.Language = tc.language
			app.ApplyLanguage()
		}
		app.Dark = tc.dark
		app.Settings.SidebarHidden = tc.hideNav
		if tc.titleBar != "" {
			app.WindowOptions(tc.titleBar)
			for i := range tc.tabs {
				app.Sessions = append(app.Sessions, domain.Session{
					ID: fmt.Sprint(i), Title: fmt.Sprintf("Terminal %02d", i+1), Status: domain.SessionConnecting,
				})
			}
			app.Active = "0"
		}
		if tc.section != "" {
			app.Section = tc.section
		}
		if tc.sftp {
			app.sftpOpen = true
			app.sftpPath = "/srv/app"
			app.sftpEntries = []sftp.Entry{
				{Name: "config", Path: "/srv/app/config", Dir: true},
				{Name: "logs", Path: "/srv/app/logs", Dir: true},
				{Name: "README.md", Path: "/srv/app/README.md", Size: 1200},
			}
			app.sftpSelected = "/srv/app/README.md"
			app.sftpPreview = "# Deploy notes\n\nRestart the service after editing.\n"
		}
		if tc.editor {
			app.BeginNewHost()
			app.hostDraft.Label = "Edge Gateway"
			app.hostDraft.Hostname = "edge-01.example.net"
			app.hostDraft.Username = "ops"
			app.hostDraft.Group = "Production"
			if tc.jumpHost {
				app.hostDraft.Label = "Home device"
				app.hostDraft.Hostname = "127.0.0.1"
				app.hostDraft.Port = 2222
				app.hostDraft.JumpHostID = "edge-1"
			}
		}
		if tc.keyEdit {
			app.BeginNewKey()
			app.keyDraft.Label = "Deploy key"
			app.keyDraft.PublicKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI..."
		}
		if tc.portEdit {
			app.BeginNewPortForward()
			app.portDraft.Label = "Database"
		}
		if tc.transfer {
			app.transfers = []domain.Transfer{
				{ID: "t1", Direction: domain.TransferUpload, LocalPath: "/tmp/site.tar", RemotePath: "/srv/app/site.tar", Status: domain.TransferRunning, Done: 65, Total: 100},
				{ID: "t2", Direction: domain.TransferDownload, LocalPath: "/tmp/log.txt", RemotePath: "/srv/app/log.txt", Status: domain.TransferDone, Done: 100, Total: 100},
				{ID: "t3", Direction: domain.TransferUpload, LocalPath: "/tmp/bad.txt", RemotePath: "/srv/app/bad.txt", Status: domain.TransferFailed, Error: "permission denied", Done: 12, Total: 100},
			}
		}
		if tc.ai {
			app.aiOpen = true
			app.aiMessages = []ai.Message{
				{Role: "user", Content: "Why is the deploy failing?"},
				{Role: "assistant", Content: "The last command shows a permission error on /srv/app.", ToolCalls: []ai.ToolCall{{Function: ai.FunctionCall{Name: "terminal.read"}}}},
				{Role: "tool", Content: "cp: cannot create regular file '/srv/app/site.tar': Permission denied"},
			}
		}
		if tc.plugins {
			root := t.TempDir()
			appToolsPlugin(t, root)
			manager, err := plugins.Open(root)
			if err != nil {
				t.Fatal(err)
			}
			defer manager.StopAll()
			app.SetPlugins(manager)
			app.pluginDetailsID = "tools"
			app.pluginViews["tools"] = &pluginView{Root: &pluginNode{Type: "column", Children: []*pluginNode{
				{Type: "text", Text: "Plugin status: ready"},
				{Type: "button", Text: "Ping", Event: "ping"},
			}}}
		}
		if tc.wasm {
			root := t.TempDir()
			if tc.list {
				appToolsPlugin(t, root)
			}
			manager, err := plugins.Open(root)
			if err != nil {
				t.Fatal(err)
			}
			app.SetPlugins(manager)
			filename, p := appPluginPackage(t)
			if tc.preview {
				app.pluginCandidate, app.pluginInstallPath = &p, filename
			} else {
				if _, err := manager.Install(filename); err != nil {
					t.Fatal(err)
				}
				if err := manager.SetGrants(p.ID, p.Permissions); err != nil {
					t.Fatal(err)
				}
				if err := manager.SetEnabled(p.ID, !tc.list); err != nil {
					t.Fatal(err)
				}
				if !tc.list {
					app.pluginDetailsID = p.ID
				}
				app.pluginViews[p.ID] = &pluginView{Root: &pluginNode{Type: "column", Children: []*pluginNode{
					{Type: "text", Text: "WASM counter: 2"},
					{Type: "button", Text: "Increment counter", Event: "increment"},
				}}}
			}
		}
		if tc.section == SectionPlugins && app.Plugins == nil {
			manager, err := plugins.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			app.SetPlugins(manager)
		}
		if tc.filtered {
			app.pluginQuery = "missing plugin"
		}
		if tc.split {
			app.OpenLocalTerminal()
			app.SplitSession(app.Active, domain.SplitHorizontal)
			defer app.CloseAll()
		}
		if tc.monitor {
			app.monitorOpen = true
			app.Sessions = []domain.Session{{ID: "monitor-demo", Title: "Production server", Status: domain.SessionConnected}}
			app.Active = "monitor-demo"
			app.monitorRun = &monitorRun{id: "monitor-demo", cancel: func() {}}
			app.monitorData["monitor-demo"] = monitorState{Snapshot: monitorFixture()}
			extensionTerminal(t, app, "monitor-demo").Feed([]byte("ops@production:~$ "))
			t.Cleanup(app.CloseAll)
		}
		if tc.open {
			app.OpenLocalTerminal()
			defer app.CloseAll()
		}
		if tc.section != "" {
			app.Section = tc.section
		}
		width := tc.width
		if width == 0 {
			width = 1180
		}
		height := tc.height
		if height == 0 {
			height = 760
		}
		tt := ui.NewTesterWith(app.View, width, height, ui.TesterOptions{Dark: tc.dark})
		tt.SetTitleBar(tc.bar)
		tt.Frame()
		tt.Frame()
		if tc.scrolled {
			tt.Scroll(1100, 380, 0, 10000)
		}
		if tc.hoverTabs {
			tabs, _ := tt.Find("Terminal tabs")
			tt.Move(tabs.X+tabs.W/2, tabs.Y+tabs.H-4)
			tt.Advance(time.Second)
		}
		file, err := os.Create(filepath.Join(dir, tc.name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, tt.Image()); err != nil {
			file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
