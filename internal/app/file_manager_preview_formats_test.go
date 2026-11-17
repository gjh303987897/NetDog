package app

import (
	"archive/zip"
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"netcatty/internal/domain"
	"netcatty/internal/filemanager"
)

func nativePreviewFile(t *testing.T, tt *ui.Tester, pane *fileManagerPane, name string, kind filemanager.PreviewKind) *filemanager.Preview {
	t.Helper()
	if _, err := pane.session.Write([]byte("/\x15" + name + "\r")); err != nil {
		t.Fatal(err)
	}
	showFilePreview(t, tt, pane)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		p := pane.session.CurrentPreview()
		if p != nil && p.Name == name && p.Kind == kind {
			tt.Frame()
			return p
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("file %s did not show a %s preview: %+v", name, kind, pane.session.CurrentPreview())
	return nil
}

func writeNativePreviewZIP(t *testing.T, file string) {
	t.Helper()
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	for _, name := range []string{"project/", "project/main.go", "project/config.json"} {
		member, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(name, "/") {
			_, _ = member.Write([]byte("sample file"))
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func checkPreviewTableScroll(t *testing.T, tt *ui.Tester, label, lastColumn string) {
	t.Helper()
	table, ok := tt.Find(label)
	if !ok {
		t.Fatalf("missing table %q", label)
	}
	tt.Scroll(table.X+table.W/2, table.Y+70, 400, 0)
	column, ok := tt.Find(lastColumn)
	if !ok || column.X < table.X || column.X+column.W > table.X+table.W+1 {
		t.Fatalf("horizontal scrolling did not reveal %q inside the preview: table=%+v column=%+v", lastColumn, table, column)
	}
	tt.Scroll(table.X+table.W/2, table.Y+70, -400, 0)
}

func TestStructuredFilePreviewControlsAndShellIsolation(t *testing.T) {
	for _, language := range []string{domain.LanguageEnglish, domain.LanguageChinese} {
		t.Run(language, func(t *testing.T) {
			dir := t.TempDir()
			fixtures := map[string]string{
				"main.go":      "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"Hello, 世界\")\n}\n",
				"config.json":  `{"server":"example.net","nested":{"enabled":true},"id":9007199254740993}`,
				"events.jsonl": "{\"level\":\"info\"}\n{\"level\":\"error\"}\n",
				"users.csv":    "name,role,note\n张三,admin,\"hello, world\"\n李四,viewer,\"line one\nline two\"\n",
				"server.log":   "BEGIN\n" + strings.Repeat("2026-11-17T10:00:00Z INFO old\n", 10000) + "2026-11-17T10:01:00Z ERROR LATEST\n",
			}
			for name, source := range fixtures {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			writeNativePreviewZIP(t, filepath.Join(dir, "files.zip"))
			a, shell := testFileManagerApp(t, dir)
			a.Settings.Language = language
			a.ApplyLanguage()
			a.openFileManager(a.Active)
			pane := waitManager(t, a, a.Active)
			tt := ui.NewTester(a.View, 1180, 760)
			nativePreviewFile(t, tt, pane, "main.go", filemanager.PreviewText)
			code := pane.previewUI.code
			if code == nil || !code.ReadOnly || code.Buffer.Language() == nil || code.Buffer.Language().Name != "Go" ||
				code.Buffer.String() != fixtures["main.go"] || code.LineNumbers != editor.LineNumbersOn {
				t.Fatal("source did not use a read-only native highlighted editor with line numbers")
			}
			for range 3 {
				tt.Frame()
			}
			if pane.previewUI.code != code {
				t.Fatal("code preview rebuilt its editor on every frame")
			}
			if err := tt.Click(a.T("Wrap lines")); err != nil {
				t.Fatal(err)
			}
			if pane.previewUI.wrap || code.SoftWrap {
				t.Fatal("the wrap control did not change the native editor")
			}
			if err := tt.Click(a.T("Text preview of %s", "main.go")); err != nil {
				t.Fatal(err)
			}
			tt.Type("not-an-edit")
			if code.Buffer.String() != fixtures["main.go"] {
				t.Fatal("the code preview allowed editing")
			}
			nativePreviewFile(t, tt, pane, "config.json", filemanager.PreviewJSON)
			if !tt.HasText(`"server": "example.net"`) || !tt.HasText(`"id": 9007199254740993`) {
				t.Fatal("JSON did not display its properties in a native tree")
			}
			root := pane.preview.JSON[0]
			if err := tt.Click("$: {3}"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyLeft)
			if pane.previewUI.json.Open.Has(root) {
				t.Fatal("JSON tree did not collapse with the keyboard")
			}
			tt.Key(0, ui.KeyRight)
			if !pane.previewUI.json.Open.Has(root) {
				t.Fatal("JSON tree did not expand with the keyboard")
			}
			if err := tt.Click(a.T("Formatted")); err != nil {
				t.Fatal(err)
			}
			if pane.previewUI.mode != 1 || !strings.Contains(pane.previewUI.formatted.Buffer.String(), "\n  \"server\"") {
				t.Fatal("JSON formatted mode is not available")
			}
			if err := tt.Click(a.T("Original text")); err != nil {
				t.Fatal(err)
			}
			if pane.previewUI.mode != 2 || pane.previewUI.code.Buffer.String() != fixtures["config.json"] {
				t.Fatal("JSON original mode changed the file contents")
			}
			nativePreviewFile(t, tt, pane, "events.jsonl", filemanager.PreviewJSONLines)
			if !tt.HasText(`"level": "info"`) || !tt.HasText(`"level": "error"`) {
				t.Fatal("JSON Lines records did not use native expandable trees")
			}
			nativePreviewFile(t, tt, pane, "users.csv", filemanager.PreviewTable)
			if !tt.HasText("name") || !tt.HasText("张三") || !tt.HasText("hello, world") {
				t.Fatal("CSV table did not show column headers and quoted cells")
			}
			checkPreviewTableScroll(t, tt, a.T("Table preview"), "note")
			if err := tt.Click(a.T("First row is a header")); err != nil {
				t.Fatal(err)
			}
			if pane.previewUI.header || !tt.HasText(a.T("Column %d", 1)) {
				t.Fatal("CSV could not show headerless data")
			}
			if err := tt.Click(a.T("Original text")); err != nil {
				t.Fatal(err)
			}
			if !pane.previewUI.original || pane.previewUI.code.Buffer.String() != fixtures["users.csv"] {
				t.Fatal("CSV original mode is not available")
			}
			p := nativePreviewFile(t, tt, pane, "server.log", filemanager.PreviewLog)
			if !p.Tail || strings.Contains(p.Text, "BEGIN") || !strings.Contains(p.Text, "LATEST") {
				t.Fatal("log preview did not default to its bounded suffix")
			}
			if err := tt.Click(a.T("Beginning")); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				tt.Frame()
				p = pane.session.CurrentPreview()
				if p != nil && p.Kind == filemanager.PreviewLog && !p.Tail {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			if p == nil || p.Tail || !strings.HasPrefix(p.Text, "BEGIN\n") {
				t.Fatal("log preview did not switch to its beginning")
			}
			if err := os.WriteFile(filepath.Join(dir, "server.log"), []byte("WARN updated\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click(a.T("Refresh preview")); err != nil {
				t.Fatal(err)
			}
			deadline = time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				tt.Frame()
				p = pane.session.CurrentPreview()
				if p != nil && p.Kind == filemanager.PreviewLog && p.Text == "WARN updated\n" {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			if p == nil || p.Text != "WARN updated\n" {
				t.Fatal("refreshing the preview did not reload the file")
			}
			nativePreviewFile(t, tt, pane, "files.zip", filemanager.PreviewArchive)
			if !tt.HasText("project/main.go") || !tt.HasText(a.T("Archive contents")) {
				t.Fatal("archive directory did not use a native table")
			}
			tt.SetSize(760, 760)
			checkPreviewTableScroll(t, tt, a.T("Archive contents"), a.T("Size"))
			shell.mu.Lock()
			sent := shell.sent
			shell.mu.Unlock()
			if sent != "" {
				t.Fatalf("preview interactions sent input to the original shell: %q", sent)
			}
		})
	}
}

func TestPreviewLanguagesAndLogHighlighting(t *testing.T) {
	for _, tc := range []struct{ name, text, language string }{
		{"main.go", "package main", "Go"},
		{"main.py", "print('hello')", "Python"},
		{"script", "#!/usr/bin/env python3\nprint(1)", "Python"},
		{"config.yaml", "enabled: true", "YAML"},
		{"config.toml", "enabled = true", "TOML"},
		{"settings.ini", "[server]\nport=22", "TOML"},
		{".env.production", "HOST=example.net", "Shell"},
		{"Dockerfile.dev", "FROM scratch", "Dockerfile"},
		{"nginx.conf", "server {\n listen 80;\n}", "Configuration"},
		{"sshd_config", "PermitRootLogin no", "Configuration"},
		{"/home/user/.ssh/config", "Host example\n HostName example.net", "Configuration"},
		{"/etc/nginx/sites-enabled/default", "server {\n listen 80;\n}", "Configuration"},
		{"payload.xml", "<server />", "XML"},
	} {
		language := previewLanguage(tc.name, tc.text)
		if language == nil || language.Name != tc.language || language.Tokenizer == nil {
			t.Fatalf("language of %s = %+v, want %s", tc.name, language, tc.language)
		}
	}
	tokens, _ := previewLogLanguage.Tokenizer.Tokenize("2026-11-17T10:00:00Z ERROR failed", 0, nil)
	var timestamp, severity bool
	for _, token := range tokens {
		timestamp = timestamp || token.Kind == editor.TokenMeta
		severity = severity || token.Kind == editor.TokenInvalid
	}
	if !timestamp || !severity {
		t.Fatal("log preview did not highlight timestamps and error levels")
	}
	if previewCell("one\n\x1b[31m") != "one↵ [31m" || len([]rune(previewCell(strings.Repeat("中", 600)))) != 513 {
		t.Fatal("untrusted table values were not bounded or control characters were retained")
	}
}

func TestStructuredFilePreviewSnapshots(t *testing.T) {
	for _, tc := range []struct {
		name, file, source, platform, language string
		kind                                   filemanager.PreviewKind
		dark                                   bool
		width                                  int
	}{
		{"file-preview-code-linux-dark.png", "main.go", "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"Hello, 世界\")\n}\n", "linux", domain.LanguageEnglish, filemanager.PreviewText, true, 1180},
		{"file-preview-json-macos-light.png", "config.json", `{"server":"example.net","port":22,"enabled":true,"services":["ssh","sftp"],"limits":{"cpu":4,"memory":"8 GiB"}}`, "darwin", domain.LanguageEnglish, filemanager.PreviewJSON, false, 1000},
		{"file-preview-log-windows-zh.png", "server.log", "2026-11-17T10:00:00Z INFO 服务器已启动\n2026-11-17T10:01:00Z WARN 网络延迟较高\n2026-11-17T10:02:00Z ERROR 连接超时\n", "windows", domain.LanguageChinese, filemanager.PreviewLog, true, 1000},
		{"file-preview-table-linux-light.png", "report.csv", "host,status,cpu\nserver-01,online,12%\nserver-02,online,38%\nserver-03,offline,0%\n", "linux", domain.LanguageEnglish, filemanager.PreviewTable, false, 1180},
		{"file-preview-archive-windows-zh-narrow.png", "package.zip", "", "windows", domain.LanguageChinese, filemanager.PreviewArchive, false, 760},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.kind == filemanager.PreviewArchive {
				writeNativePreviewZIP(t, filepath.Join(dir, tc.file))
			} else if err := os.WriteFile(filepath.Join(dir, tc.file), []byte(tc.source), 0o600); err != nil {
				t.Fatal(err)
			}
			a, _ := testFileManagerApp(t, dir)
			a.Settings.Language, a.Dark = tc.language, tc.dark
			a.ApplyLanguage()
			a.WindowOptions(tc.platform)
			a.openFileManager(a.Active)
			pane := waitManager(t, a, a.Active)
			tt := ui.NewTesterWith(a.View, tc.width, 760, ui.TesterOptions{Dark: tc.dark})
			nativePreviewFile(t, tt, pane, tc.file, tc.kind)
			tt.SetSize(tc.width-60, 600)
			tt.SetSize(tc.width, 760)
			bounds, ok := tt.Find(a.T("File preview"))
			if !ok || bounds.W <= 0 || bounds.X+bounds.W > float32(tc.width)+1 {
				t.Fatalf("preview widened the workspace outside the window: %+v", bounds)
			}
			refresh, ok := tt.Find(a.T("Refresh preview"))
			if !ok || refresh.X+refresh.W > float32(tc.width)+1 {
				t.Fatalf("preview controls are clipped outside the window: %+v", refresh)
			}
			file, err := os.Create(filepath.Join("testdata", tc.name))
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
		})
	}
}
