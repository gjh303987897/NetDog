// Package maintenance contains repository checks and GitHub event validation.
// It is independent of the desktop application's runtime.
package maintenance

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"netcatty/internal/pluginbuild"
)

var localScript = regexp.MustCompile(`(?:\.github/)?scripts/[a-zA-Z0-9_./-]+`)
var nodeWorkflow = regexp.MustCompile(`(?m)(?:^|[\s:;&|])(?:node|nodejs|npm|npx|pnpm|yarn|bun|bunx)(?:\s|$)|actions/setup-node@`)

// CheckNative rejects web frontends and broken local workflow references.
// Historical designs under docs and generated packages under dist are excluded.
func CheckNative(root string) error {
	for _, name := range []string{"electron", "application", "components", "frontend", "electron-builder.config.cjs", "vite.config.ts", "vite.config.js"} {
		if _, err := os.Stat(filepath.Join(root, name)); err == nil {
			return fmt.Errorf("obsolete frontend entry: %s", name)
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	var config map[string]json.RawMessage
	if err := readJSON(filepath.Join(root, "mygo.json"), &config); err != nil {
		return err
	}
	for _, field := range []string{"devUrl", "devCommand", "buildCommand", "frontendDist", "bindings"} {
		if value, ok := config[field]; ok && string(value) != `""` && string(value) != "null" {
			return fmt.Errorf("mygo.json configures a web frontend: %s", field)
		}
	}
	var linux struct {
		WebView *bool `json:"webview"`
	}
	if err := json.Unmarshal(config["linux"], &linux); err != nil || linux.WebView == nil || *linux.WebView {
		return fmt.Errorf("mygo.json must set linux.webview to false so native packages do not require WebKitGTK")
	}
	if _, err := os.Stat(filepath.Join(root, "plugins", "ffmpeg-log", "plugin.json")); err == nil {
		if err := pluginbuild.Check(root); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch rel {
			case ".git", "dist", "docs", "public", "node_modules", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		switch entry.Name() {
		case "package.json", "package-lock.json", "npm-shrinkwrap.json", ".npmrc",
			"yarn.lock", ".yarnrc", ".yarnrc.yml", "pnpm-lock.yaml", "pnpm-workspace.yaml",
			"bun.lock", "bun.lockb":
			return fmt.Errorf("Node package configuration %s is not allowed; use Go modules and MyGo commands", rel)
		}
		switch filepath.Ext(path) {
		case ".tsx", ".jsx", ".html", ".vue", ".svelte":
			return fmt.Errorf("web UI source outside historical docs: %s", rel)
		case ".js", ".ts", ".mjs", ".cjs":
			return fmt.Errorf("JavaScript/TypeScript source outside historical docs: %s", rel)
		case ".go":
			return checkGoUI(path)
		case ".yml", ".yaml":
			if !strings.HasPrefix(filepath.ToSlash(rel), ".github/workflows/") {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if strings.Contains(string(data), "electron-builder") {
				return fmt.Errorf("%s still refers to the removed Electron builder", rel)
			}
			if nodeWorkflow.Match(data) {
				return fmt.Errorf("%s requires Node tooling; use Go maintenance and build commands", rel)
			}
			for _, script := range localScript.FindAllString(string(data), -1) {
				if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(script))); err != nil {
					return fmt.Errorf("%s references missing %s", rel, script)
				}
			}
		}
		return nil
	})
}

func checkGoUI(path string) error {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		return err
	}
	aliases := map[string]bool{}
	for _, imp := range file.Imports {
		name, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return err
		}
		if name != "github.com/egoist/mygo/ui" && name != "github.com/egoist/mygo" {
			continue
		}
		alias := filepath.Base(name)
		if imp.Name != nil {
			alias = imp.Name.Name
		}
		if alias == "." {
			return fmt.Errorf("%s: use named MyGo imports so native UI checks can inspect them", path)
		}
		aliases[alias] = true
	}
	var violation error
	ast.Inspect(file, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if ok {
			pkg, ok := selector.X.(*ast.Ident)
			if ok && aliases[pkg.Name] {
				switch selector.Sel.Name {
				case "WebView", "NewWebView", "NativeWebView":
					violation = fmt.Errorf("%s uses %s.%s; built-in views must stay native", path, pkg.Name, selector.Sel.Name)
				}
			}
		}
		literal, ok := node.(*ast.CompositeLit)
		if !ok {
			return true
		}
		typ, ok := literal.Type.(*ast.SelectorExpr)
		if !ok || typ.Sel.Name != "WindowOptions" {
			return true
		}
		pkg, ok := typ.X.(*ast.Ident)
		if !ok || !aliases[pkg.Name] {
			return true
		}
		for _, element := range literal.Elts {
			kv, ok := element.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key, ok := kv.Key.(*ast.Ident)
			if ok && (key.Name == "URL" || key.Name == "HTML") {
				violation = fmt.Errorf("%s configures a web window through %s", path, key.Name)
			}
		}
		return true
	})
	return violation
}

func readJSON(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// NativeGoFlags preserves existing build flags while disabling webview support.
func NativeGoFlags(flags string) string {
	fields := strings.Fields(flags)
	var other, tags []string
	for _, field := range fields {
		if value, ok := strings.CutPrefix(field, "-tags="); ok {
			tags = append(tags, value)
		} else {
			other = append(other, field)
		}
	}
	tags = append(tags, "mygo_nowebview")
	return strings.Join(append(other, "-tags="+strings.Join(tags, ",")), " ")
}
