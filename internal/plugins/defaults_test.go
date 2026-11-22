package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetratelabs/wabin/binary"

	"netdog/internal/domain"
	"netdog/internal/plugins/builtin"
	"netdog/internal/store"
)

func TestRenamedDefaultsKeepPreviousPreferences(t *testing.T) {
	root := t.TempDir()
	err := store.SavePluginState(root, store.PluginState{Plugins: map[string]store.PluginPreferences{
		"netcatty.ffmpeg-log":       {Enabled: false},
		"netcatty.markdown-preview": {Removed: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := OpenWithDefaults(root)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.StopAll()
	for _, p := range manager.List() {
		if p.ID == builtin.MarkdownID || (p.ID == builtin.FFmpegID && p.Enabled) {
			t.Fatalf("previous choice was lost for %s", p.ID)
		}
	}
	if len(manager.List()) != 3 {
		t.Fatal("unexpected bundled plugins after migration")
	}
}

func TestDefaultPluginLifecycleAndPersistentChoices(t *testing.T) {
	root := t.TempDir()
	m, err := OpenWithDefaults(root)
	if err != nil {
		t.Fatal(err)
	}
	defer m.StopAll()
	if len(m.List()) != 4 || !m.DefaultActive(builtin.FFmpegID) || !m.DefaultActive(builtin.MarkdownID) ||
		!m.DefaultActive(builtin.GitStatusID) || !m.DefaultActive(builtin.DockerPSID) {
		t.Fatal("application defaults were not registered and started")
	}
	if err := m.SetEnabled(builtin.FFmpegID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Call(builtin.FFmpegID, "view.get", nil, time.Second); err == nil {
		t.Fatal("disabled default executed")
	}
	if err := m.Uninstall(builtin.MarkdownID); err != nil {
		t.Fatal(err)
	}
	if err := m.Reload(); err != nil {
		t.Fatal(err)
	}
	if len(m.List()) != 3 || m.DefaultActive(builtin.FFmpegID) || m.DefaultActive(builtin.MarkdownID) {
		t.Fatal("reload reset user choices")
	}
	reopened, err := OpenWithDefaults(root)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.StopAll()
	if len(reopened.List()) != 3 || reopened.DefaultActive(builtin.FFmpegID) || reopened.DefaultActive(builtin.MarkdownID) {
		t.Fatal("restart reset disabled/removed defaults")
	}
	if err := reopened.RestoreDefaults(); err != nil {
		t.Fatal(err)
	}
	if !reopened.DefaultActive(builtin.MarkdownID) || reopened.DefaultActive(builtin.FFmpegID) {
		t.Fatal("restore failed or reset a disabled existing default")
	}
	if err := reopened.SetEnabled(builtin.FFmpegID, true); err != nil {
		t.Fatal(err)
	}
	if !reopened.DefaultActive(builtin.FFmpegID) {
		t.Fatal("enabled default did not start")
	}
	if _, err := reopened.Call(builtin.MarkdownID, "document.preview", map[string]any{"text": "# Heading"}, time.Second); err != nil {
		t.Fatal(err)
	}
	epoch := reopened.DefaultEpoch(builtin.FFmpegID)
	if err := reopened.RestoreDefaults(); err != nil || reopened.DefaultEpoch(builtin.FFmpegID) != epoch {
		t.Fatal("restoring defaults restarted an existing plugin")
	}
}

func TestDefaultPluginsExecuteRealWASMAndKeepUIOnlyGrants(t *testing.T) {
	m, err := OpenWithDefaults(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.StopAll()
	for _, p := range m.List() {
		m.mu.Lock()
		run := m.running[p.ID]
		m.mu.Unlock()
		if run == nil || run.engine == nil || !run.engine.plugin.FunctionExists("netdog_call") {
			t.Fatal("default plugin did not instantiate a WASM module")
		}
		if grants := m.Grants(p.ID); len(grants) != 1 || grants[0] != domain.PluginPermissionUI {
			t.Fatalf("unexpected default grants: %v", grants)
		}
		if err := m.SetGrants(p.ID, []string{"ui", "storage"}); err == nil {
			t.Fatal("default policy was changed through the installation API")
		}
		if err := verifyWASM(p, []byte("corrupt")); err == nil {
			t.Fatal("invalid bundled code accepted")
		}
	}
	raw, err := m.Call(builtin.FFmpegID, "terminal.snapshot", map[string]any{
		"session": "one", "locale": "zh-Hans",
		"text": "ffmpeg version test\nInput #0, mov:\nDuration: 00:02:00.00\nframe= 300 fps=30 time=00:00:30.00 speed=2.00x\n",
	}, time.Second)
	if err != nil || !strings.Contains(string(raw), "正在编码") || !strings.Contains(string(raw), `"value":0.25`) {
		t.Fatalf("FFmpeg WASM response: %s %v", raw, err)
	}
	raw, err = m.Call(builtin.MarkdownID, "document.preview", map[string]any{"text": "# 中文标题"}, time.Second)
	if err != nil || !strings.Contains(string(raw), "# 中文标题") {
		t.Fatalf("Markdown WASM response: %s %v", raw, err)
	}
	raw, err = m.Call(builtin.MarkdownID, "terminal.snapshot", map[string]any{
		"text": "$ cat \"中文 文档.md\"\r\n# 自动预览\r\n\r\n- 内容\r\n$ \r\n",
	}, time.Second)
	var preview struct {
		Token string `json:"token"`
		Name  string `json:"name"`
		View  struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"view"`
	}
	if err != nil || json.Unmarshal(raw, &preview) != nil || preview.Token == "" ||
		preview.Name != "中文 文档.md" || preview.View.Type != "markdown" || preview.View.Text != "# 自动预览\n\n- 内容\n" {
		t.Fatalf("automatic cat WASM response: %s %v", raw, err)
	}
	for _, text := range []string{
		"$ cat README.md\r\n# Incomplete\r\n",
		"$ cat README.txt\r\n# Ordinary cat\r\n$ \r\n",
		"$ cat missing.md\r\ncat: missing.md: No such file\r\n$ \r\n",
	} {
		raw, err = m.Call(builtin.MarkdownID, "terminal.snapshot", map[string]any{"text": text}, time.Second)
		if err != nil || string(raw) != "null" {
			t.Fatalf("invalid cat rendered in WASM: %s %v", raw, err)
		}
	}
}

func TestDefaultWASMTextTransfers(t *testing.T) {
	m, err := OpenWithDefaults(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.StopAll()
	// Exercise bulk Extism memory transfers and every possible byte tail,
	// including UTF-8. Full-size payloads have a separate deadline test.
	for _, size := range []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9} {
		text := "# 中文标题\n" + strings.Repeat("m", size)
		raw, err := m.Call(builtin.MarkdownID, "document.preview", map[string]any{"text": text}, maxCallDuration)
		var node struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &node); err != nil || node.Type != "markdown" || node.Text != text {
			t.Fatalf("document changed at size %d: %v", len(text), err)
		}
	}
}

func TestFFmpegWASMOnlyShowsActualProcessing(t *testing.T) {
	m, err := OpenWithDefaults(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.StopAll()
	call := func(text string, visible bool) {
		t.Helper()
		raw, err := m.Call(builtin.FFmpegID, "terminal.snapshot", map[string]any{
			"session": "version-query", "text": text,
		}, maxCallDuration)
		if err != nil {
			t.Fatal(err)
		}
		if (strings.TrimSpace(string(raw)) != "null") != visible {
			t.Fatalf("unexpected progress visibility for %q: %s", text, raw)
		}
	}
	const banner = "ffmpeg version 9.0.2-full_build\nconfiguration: --enable-gpl\n"
	const input = "Input #0, mov:\nDuration: 00:02:00.00\n"
	const progress = "frame=300 fps=30 time=00:00:30.00 speed=2x\n"
	call(banner, false)
	call(banner+input, false)
	call(banner+input+progress, true)
	call(banner+input+progress+"progress=end\n", false)
	call(banner+input+progress+"progress=end\n$ echo next\nnext\n$ ", false)
	call(banner+input+progress+"progress=end\n"+banner+input+progress, true)
	call(banner+input+progress+"Conversion failed!\n", false)
	call(banner+input+progress+"frame=600 fps=30 Lsize=2048kB time=00:01:00.00 speed=2x\n", false)
	call(banner+input+progress+"[out#0/mp4 @ 0x1234] video:123kB audio:1kB muxing overhead: 0.1%\n", false)
	call(banner+input+progress+banner, false)
	// Old machine-readable progress in terminal history must also be ignored.
	call("out_time_us=30000000\nprogress=end\n"+banner, false)
	call(input+"video:123kB audio:1kB muxing overhead: 0.1%\n", false)
}

func TestDefaultPluginsCannotBeReplacedByPackagesOrManifests(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "fake")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	code := binary.EncodeModule(fixtureModule(`{"result":true}`, false, false))
	spoof := manifestFor(code)
	spoof.ID = builtin.MarkdownID
	raw, _ := json.Marshal(spoof)
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, spoof.Entrypoint), code, 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := OpenWithDefaults(root)
	if err != nil {
		t.Fatal(err)
	}
	defer m.StopAll()
	for _, p := range m.List() {
		if p.RuntimeKind() != domain.PluginRuntimeWASM || !p.Bundled || p.Validate() != nil {
			t.Fatal("default was not a valid bundled WASM plugin")
		}
	}
	p := manifestFor(code)
	p.ID = builtin.FFmpegID
	if err := m.Uninstall(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Install(writePackage(t, p, code, nil)); err == nil {
		t.Fatal("removed default ID was hijacked by a package")
	}
	fake := domain.Plugin{ID: "fake", Runtime: "builtin", Enabled: true}
	if err := fake.Validate(); err == nil {
		t.Fatal("manifest was allowed to register native code")
	}
}

func TestManifestsCannotClaimDefaultStartupAndGrants(t *testing.T) {
	root := t.TempDir()
	code := binary.EncodeModule(fixtureModule(`{"result":true}`, false, false))
	p := manifestFor(code)
	p.Permissions = []string{domain.PluginPermissionUI}
	p.Enabled = true
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["bundled"] = true
	data, _ = json.Marshal(manifest)
	dir := filepath.Join(root, p.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, p.Entrypoint), code, 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := OpenWithDefaults(root)
	if err != nil {
		t.Fatal(err)
	}
	defer m.StopAll()
	found := false
	for _, installed := range m.List() {
		if installed.ID == p.ID {
			found = true
			if installed.Bundled || installed.Enabled || m.State(p.ID) != "stopped" || len(m.Grants(p.ID)) != 0 {
				t.Fatal("disk manifest obtained the default plugins' host policy")
			}
		}
	}
	if !found {
		t.Fatal("WASM fixture was not loaded")
	}
	if err := m.SetEnabled(p.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(p.ID); err == nil {
		t.Fatal("ungranted plugin started after claiming bundled origin")
	}
}
