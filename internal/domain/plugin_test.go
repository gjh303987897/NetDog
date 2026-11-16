package domain

import (
	"strings"
	"testing"
)

func TestPluginManifestCompatibility(t *testing.T) {
	legacy := Plugin{ID: "legacy", Command: "plugin.sh"}
	if err := legacy.Validate(); err == nil {
		t.Fatal("legacy process plugin accepted")
	}
	base := Plugin{ID: "org.example.counter", Runtime: PluginRuntimeWASM, APIVersion: 1,
		Entrypoint: "plugin.wasm", SHA256: strings.Repeat("a", 64), Permissions: []string{"ui", "storage"}}
	if err := base.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*Plugin){
		"id":          func(p *Plugin) { p.ID = "../escape" },
		"api":         func(p *Plugin) { p.APIVersion = 2 },
		"path":        func(p *Plugin) { p.Entrypoint = "../plugin.wasm" },
		"windows":     func(p *Plugin) { p.Entrypoint = `C:\plugin.wasm` },
		"command":     func(p *Plugin) { p.Command = "sh" },
		"hash":        func(p *Plugin) { p.SHA256 = "bad" },
		"permissions": func(p *Plugin) { p.Permissions = []string{"shell"} },
		"duplicates":  func(p *Plugin) { p.Permissions = []string{"ui", "ui"} },
		"runtime":     func(p *Plugin) { p.Runtime = "unknown" },
		"builtin":     func(p *Plugin) { p.Runtime = "builtin" },
		"process":     func(p *Plugin) { p.Runtime = "process" },
		"missing":     func(p *Plugin) { p.Runtime = "" },
	} {
		t.Run(name, func(t *testing.T) {
			p := base
			mutate(&p)
			if err := p.Validate(); err == nil {
				t.Fatal("invalid manifest accepted")
			}
		})
	}
}

func TestPluginMatchesMetadata(t *testing.T) {
	p := Plugin{ID: "org.example.counter", Name: "Counter", Description: "Persistent statistics",
		Author: "Example Team", Version: "1.2.3", Runtime: PluginRuntimeWASM}
	for _, query := range []string{"", "  ", "COUNTER", "example statistics", "wasm 1.2.3", "team"} {
		if !p.Matches(query) {
			t.Errorf("did not match %q", query)
		}
	}
	for _, query := range []string{"ssh", "counter missing", "2.0.0"} {
		if p.Matches(query) {
			t.Errorf("unexpected match for %q", query)
		}
	}
	if (Plugin{ID: "legacy"}).RuntimeKind() != "" {
		t.Fatal("missing runtime was promoted to an executable kind")
	}
}
