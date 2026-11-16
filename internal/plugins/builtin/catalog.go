// Package builtin distributes the application's default WASM modules.
// It embeds guest bytes and metadata, never native plugin implementations.
package builtin

import (
	"embed"
	"encoding/json"
	"fmt"

	"netcatty/internal/domain"
	"netcatty/sdk/plugin"
)

//go:generate go run ../../../cmd/netcatty-plugin build-defaults -root ../../..

//go:embed modules/*/plugin.json modules/*/plugin.wasm
var modules embed.FS

const (
	FFmpegID   = "netcatty.ffmpeg-log"
	MarkdownID = "netcatty.markdown-preview"
	MaxText    = plugin.MaxText
)

func Reserved(id string) bool { return id == FFmpegID || id == MarkdownID }

func Module(id string) (domain.Plugin, []byte, error) {
	name := ""
	switch id {
	case FFmpegID:
		name = "ffmpeg-log"
	case MarkdownID:
		name = "markdown-preview"
	default:
		return domain.Plugin{}, nil, fmt.Errorf("unknown default plugin")
	}
	raw, err := modules.ReadFile("modules/" + name + "/plugin.json")
	if err != nil {
		return domain.Plugin{}, nil, err
	}
	var p domain.Plugin
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, nil, err
	}
	if err := p.Validate(); err != nil {
		return p, nil, err
	}
	if p.ID != id || p.Entrypoint != "plugin.wasm" {
		return p, nil, fmt.Errorf("invalid default plugin manifest")
	}
	code, err := modules.ReadFile("modules/" + name + "/plugin.wasm")
	p.Bundled, p.Enabled = true, true
	return p, code, err
}

func Catalog() ([]domain.Plugin, error) {
	var result []domain.Plugin
	for _, id := range []string{FFmpegID, MarkdownID} {
		p, _, err := Module(id)
		if err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, nil
}
