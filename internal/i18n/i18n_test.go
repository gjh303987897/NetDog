package i18n

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	mygoi18n "github.com/egoist/mygo/i18n"

	"netcatty/internal/domain"
)

func TestTranslationsAndFallback(t *testing.T) {
	for _, tc := range []struct {
		locale, source, want string
		args                 []any
	}{
		{"en", "Settings", "Settings", nil},
		{"zh-Hans", "Settings", "设置", nil},
		{"zh-CN", "Settings", "设置", nil},
		{"en-US", "Settings", "Settings", nil},
		{"fr", "Settings", "Settings", nil},
		{"zh-Hans", "Unknown diagnostic", "Unknown diagnostic", nil},
		{"zh-Hans", "Delete %s?", "删除 Settings？", []any{"Settings"}},
		{"zh-Hans", "%d hosts", "3 台主机", []any{3}},
		{"zh-Hans", "Font size: %.0f", "字号：14", []any{float64(14)}},
		{"zh-Hans", "Read and write this plugin's private data (up to 1 MiB)", "读写此插件的私有数据（最多 1 MiB）", nil},
		{"zh-Hans", "%s image · %d × %d pixels", "PNG 图片 · 480 × 300 像素", []any{"PNG", 480, 300}},
		{"zh-Hans", "Image preview of %s", "图片预览：示例.png", []any{"示例.png"}},
		{"zh-Hans", "Enable file previews", "启用文件预览", nil},
	} {
		if got := Tr(tc.locale, tc.source, tc.args...); got != tc.want {
			t.Errorf("Tr(%q, %q) = %q, want %q", tc.locale, tc.source, got, tc.want)
		}
	}
	message := M("Opened %s", "用户主机")
	if message.Text("en") != "Opened 用户主机" || message.Text("zh-Hans") != "已打开 用户主机" {
		t.Fatal("stored status cannot be redisplayed in another language")
	}
}

func TestShortcutActionTranslations(t *testing.T) {
	for _, definition := range domain.ShortcutDefinitions() {
		for _, locale := range []string{"en", "zh-Hans"} {
			if _, _, found := catalog.Message(locale, definition.Label); !found {
				t.Errorf("%s: missing shortcut label %q", locale, definition.Label)
			}
		}
	}
}

func TestCatalogParityAndFormatting(t *testing.T) {
	read := func(tag string) map[string]string {
		t.Helper()
		data, err := files.ReadFile("locales/" + tag + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var texts map[string]string
		if err := json.Unmarshal(data, &texts); err != nil {
			t.Fatal(err)
		}
		delete(texts, "@@locale")
		return texts
	}
	en, zh := read("en"), read("zh-Hans")
	if len(en) != len(zh) {
		t.Fatalf("catalog key count differs: en=%d zh=%d", len(en), len(zh))
	}
	verbs := regexp.MustCompile(`%(?:\.\d+)?[dsf]`)
	for key, source := range en {
		translated, ok := zh[key]
		if !ok || strings.TrimSpace(translated) == "" {
			t.Errorf("missing Chinese translation for %q", key)
			continue
		}
		if !slices.Equal(verbs.FindAllString(source, -1), verbs.FindAllString(translated, -1)) {
			t.Errorf("format arguments differ for %q", key)
		}
		for tag, text := range map[string]string{"en": source, "zh-Hans": translated} {
			message, err := mygoi18n.ParseMessage(text)
			if err != nil {
				t.Errorf("%s %q: %v", tag, key, err)
				continue
			}
			if len(message.Args()) != 0 {
				t.Errorf("%s %q unexpectedly requires ICU arguments", tag, key)
			}
			if got := catalog.Format(tag, key, nil); got != text {
				t.Errorf("%s %q parses differently: %q", tag, key, got)
			}
		}
	}
}

// Catch newly introduced host text that calls T/M but forgets the resources.
func TestLiteralMessageCoverage(t *testing.T) {
	sources, err := filepath.Glob("../app/*.go")
	if err != nil {
		t.Fatal(err)
	}
	sources = append(sources, "../../main.go")
	fileManagerSources, err := filepath.Glob("../filemanager/*.go")
	if err != nil {
		t.Fatal(err)
	}
	sources = append(sources, fileManagerSources...)
	for _, file := range sources {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(node, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			managerNotice := ok && strings.Contains(file, "filemanager") && selector.Sel.Name == "notice"
			if !ok || (selector.Sel.Name != "T" && selector.Sel.Name != "M" &&
				!(strings.Contains(file, "filemanager") && (selector.Sel.Name == "text" || selector.Sel.Name == "label")) &&
				!managerNotice) {
				return true
			}
			arg := 0
			if managerNotice {
				arg = 1
			}
			if len(call.Args) <= arg {
				return true
			}
			literal, ok := call.Args[arg].(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			key, _ := strconv.Unquote(literal.Value)
			if _, _, ok := catalog.Message("en", key); !ok {
				t.Errorf("%s: missing source message %q", fset.Position(literal.Pos()), key)
			}
			return true
		})
	}
}
