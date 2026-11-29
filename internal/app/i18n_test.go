package app

import (
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	"netdog/internal/plugins"
	"netdog/internal/store"
)

func TestLanguageSwitchThroughSettingsAndRelaunch(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := New()
	defer app.CloseAll()
	if err := app.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	// A live session must survive switching languages.
	app.Sessions = []domain.Session{{ID: "existing", Title: "User terminal", Status: domain.SessionConnecting}}
	app.Active = "existing"
	app.Section = SectionSettings
	tt := ui.NewTester(app.View, 860, 560)
	if err := tt.Click("Interface language"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("简体中文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, text := range []string{"设置", "语言", "切换语言后立即生效。", "密钥管理", "端口转发", "插件"} {
		if !tt.HasText(text) {
			t.Errorf("missing translated interface text %q", text)
		}
	}
	if app.Settings.Language != domain.LanguageChinese || len(app.Sessions) != 1 || app.Active != "existing" {
		t.Fatal("language change lost settings or a live session")
	}
	if err := tt.Click("主题"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("深色"); err != nil {
		t.Fatal(err)
	}
	if app.Settings.ThemeMode != domain.ThemeDark {
		t.Fatal("translated theme option did not preserve the stable configuration value")
	}
	if err := tt.Click("界面风格"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("液态玻璃"); err != nil {
		t.Fatal(err)
	}
	if app.Settings.UIStyle != domain.UIStyleGlass {
		t.Fatal("translated UI style did not preserve the stable configuration value")
	}
	restored := New()
	defer restored.CloseAll()
	if err := restored.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	if restored.Settings.Language != domain.LanguageChinese || restored.T("Settings") != "设置" ||
		restored.Settings.UIStyle != domain.UIStyleGlass {
		t.Fatal("language and UI style were not restored at launch")
	}
	if err := tt.Click("界面语言"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("English"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Settings") || tt.HasText("切换语言后立即生效。") {
		t.Fatal("switching back to English did not update the frame")
	}
	if err := tt.Click("Interface language"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Follow system"); err != nil {
		t.Fatal(err)
	}
	if app.Settings.Language != domain.LanguageSystem {
		t.Fatal("cannot return to following the system language")
	}
}

func TestChineseViewsPreserveUserAndPluginText(t *testing.T) {
	app := New()
	app.Section = SectionServices
	app.Settings.Language = domain.LanguageChinese
	app.Hosts = []domain.Host{domain.NormalizeHost(domain.Host{ID: "user", Label: "Settings", Hostname: "example.net", Protocol: domain.ProtocolSSH})}
	tt := ui.NewTester(app.View, 1000, 680)
	if !tt.HasText("服务") || !tt.HasText("还没有保存的 VNC 连接。") {
		t.Fatal("services page is not translated")
	}
	if err := tt.Click("主机"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Settings") || !tt.HasText("已知主机") || tt.HasText("已保存主机") || tt.HasText("已保存的 VNC 连接") {
		t.Fatal("host UI is not translated or user host name was translated")
	}
	if err := tt.Click("新建主机"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("主机地址") || !tt.HasText("用户名") || !tt.HasText("测试连接") {
		t.Fatal("host editor was not translated")
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("请填写主机地址") {
		t.Fatal("host validation was not translated")
	}
	manager, err := plugins.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app.SetPlugins(manager)
	if err := tt.Click("插件"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("安装插件包") || !tt.HasText("尚未安装插件") {
		t.Fatal("plugin manager was not translated")
	}
	if err := tt.Click("命令片段"); err != nil {
		t.Fatal(err)
	}
	app.Snippets = []domain.Snippet{{ID: "user-snippet", Label: "Save", Command: "echo Settings"}}
	tt.Frame()
	if !tt.HasText("Save") || !tt.HasText("echo Settings") || !tt.HasText("运行") {
		t.Fatal("snippet user data was translated or UI was not translated")
	}
	pluginTester := ui.NewTester(func(c *ui.Context) {
		aNode := &pluginNode{Type: "column", Children: []*pluginNode{
			{Type: "text", Text: "Settings"},
			{Type: "button", Text: "Save"},
		}}
		app.pluginViewNode(c, "user-plugin", aNode, 0)
	}, 400, 200)
	if !pluginTester.HasText("Settings") || !pluginTester.HasText("Save") ||
		pluginTester.HasText("设置") || pluginTester.HasText("保存") {
		t.Fatal("plugin-provided text was translated by the host")
	}
}

func TestStoredStatusesFollowLanguageAndConcurrentReads(t *testing.T) {
	app := New()
	app.notice = i18n.M("Opened %s", "Settings")
	app.pluginNotice = i18n.M("%s installed. Review permissions, then enable and start it.", "My Plugin")
	app.syncStatus = i18n.M("Uploaded vault metadata")
	app.updateStatus = i18n.M("Version %s is available", "1.2.3")
	app.portStatus["test"] = i18n.M("Listening on 127.0.0.1:%d", 8080)
	if err := app.SetLanguage(domain.LanguageChinese); err != nil {
		t.Fatal(err)
	}
	if app.SyncStatus() != "已上传配置信息" || app.UpdateStatus() != "版本 1.2.3 可用" ||
		app.PortStatus("test") != "正在监听 127.0.0.1:8080" || app.notice.Text(app.Locale()) != "已打开 Settings" {
		t.Fatal("existing status did not change language")
	}
	exitCode := 12
	if app.sessionStatusLabel(domain.Session{Status: domain.SessionClosed, ExitCode: &exitCode}) != "已退出，代码 12" {
		t.Fatal("session exit status did not translate")
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 100 {
			_ = app.T("Trust the key for %s?", "user.example")
			_ = app.UpdateStatus()
			_ = app.SyncStatus()
		}
	}()
	for range 100 {
		_ = app.SetLanguage(domain.LanguageEnglish)
		_ = app.SetLanguage(domain.LanguageChinese)
	}
	wg.Wait()
}

func TestSyncKeepsLanguageOnThisDevice(t *testing.T) {
	app := New()
	if err := app.SetLanguage(domain.LanguageChinese); err != nil {
		t.Fatal(err)
	}
	portable := app.portableState()
	if portable.Settings.Language != domain.LanguageSystem {
		t.Fatal("portable sync contains the device's language choice")
	}
	portable.Settings.Language = domain.LanguageEnglish
	app.applySyncedState(portable, time.Now())
	if app.Settings.Language != domain.LanguageChinese || app.T("Settings") != "设置" {
		t.Fatal("remote settings overwrote the device's language")
	}
}
