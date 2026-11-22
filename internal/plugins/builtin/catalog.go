// Package builtin distributes the application's default WASM modules.
// It embeds guest bytes and metadata, never native plugin implementations.
package builtin

import (
	"embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"netdog/internal/domain"
	"netdog/sdk/plugin"
)

//go:generate go run ../../../cmd/netdog-plugin build-defaults -root ../../..

//go:embed modules/*/plugin.json modules/*/plugin.wasm
var modules embed.FS

const (
	FFmpegID    = "netdog.ffmpeg-log"
	MarkdownID  = "netdog.markdown-preview"
	GitStatusID = "netdog.git-status"
	DockerPSID  = "netdog.docker-ps"
	MaxText     = plugin.MaxText
)

var defaults = [...]string{FFmpegID, MarkdownID, GitStatusID, DockerPSID}

func Reserved(id string) bool {
	return slices.Contains(defaults[:], id) || RenamedID(id) != ""
}

// RenamedID maps only the old bundled IDs to their new names.
func RenamedID(id string) string {
	if name, ok := strings.CutPrefix(id, "netcatty."); ok {
		current := "netdog." + name
		if slices.Contains(defaults[:], current) {
			return current
		}
	}
	return ""
}

func Module(id string) (domain.Plugin, []byte, error) {
	if !slices.Contains(defaults[:], id) {
		return domain.Plugin{}, nil, fmt.Errorf("unknown default plugin")
	}
	name := id[len("netdog."):]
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
