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
	FFmpegID    = "netcatty.ffmpeg-log"
	MarkdownID  = "netcatty.markdown-preview"
	GitStatusID = "netcatty.git-status"
	DockerPSID  = "netcatty.docker-ps"
	MaxText     = plugin.MaxText
)

var defaults = [...]string{FFmpegID, MarkdownID, GitStatusID, DockerPSID}

func Reserved(id string) bool {
	switch id {
	case FFmpegID, MarkdownID, GitStatusID, DockerPSID:
		return true
	}
	return false
}

func Module(id string) (domain.Plugin, []byte, error) {
	if !Reserved(id) {
		return domain.Plugin{}, nil, fmt.Errorf("unknown default plugin")
	}
	name := id[len("netcatty."):]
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
	for _, id := range defaults {
		p, _, err := Module(id)
		if err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, nil
}
