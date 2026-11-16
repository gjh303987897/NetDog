package domain

import (
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"strings"
)

const (
	PluginRuntimeProcess = "process"
	PluginRuntimeWASM    = "wasm"
	PluginRuntimeBuiltin = "builtin"
	PluginAPIVersion     = 1
	PluginPermissionUI   = "ui"
	PluginPermissionKV   = "storage"
)

var pluginID = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,79}$`)

func ValidPluginID(id string) bool { return pluginID.MatchString(id) }

// Plugin is a versioned plugin manifest. Missing runtime preserves legacy
// locally installed process plugins; installable packages must explicitly use WASM.
type Plugin struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version,omitempty"`
	Description string   `json:"description,omitempty"`
	Author      string   `json:"author,omitempty"`
	Runtime     string   `json:"runtime,omitempty"`
	APIVersion  int      `json:"apiVersion,omitempty"`
	Entrypoint  string   `json:"entrypoint,omitempty"`
	SHA256      string   `json:"sha256,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
	Command     string   `json:"command,omitempty"`
	Args        []string `json:"args,omitempty"`
	Enabled     bool     `json:"enabled"`
}

func (p Plugin) RuntimeKind() string {
	if p.Runtime == "" {
		return PluginRuntimeProcess
	}
	return p.Runtime
}

// Validate checks disk manifests before installation/execution. Built-in native
// modules are registered by the application catalog, never by a manifest.
func (p Plugin) Validate() error {
	if !ValidPluginID(p.ID) {
		return fmt.Errorf("invalid plugin ID %q", p.ID)
	}
	switch p.RuntimeKind() {
	case PluginRuntimeProcess:
		if strings.TrimSpace(p.Command) == "" {
			return fmt.Errorf("process plugin needs a command")
		}
	case PluginRuntimeWASM:
		if p.APIVersion != PluginAPIVersion {
			return fmt.Errorf("unsupported plugin API version %d (supported: %d)", p.APIVersion, PluginAPIVersion)
		}
		if p.Command != "" || len(p.Args) != 0 {
			return fmt.Errorf("WASM plugins cannot declare a process command")
		}
		if p.Entrypoint == "" || path.Clean(p.Entrypoint) != p.Entrypoint ||
			strings.ContainsAny(p.Entrypoint, `\:`) || strings.HasPrefix(p.Entrypoint, "/") ||
			strings.HasPrefix(p.Entrypoint, "../") || !strings.HasSuffix(p.Entrypoint, ".wasm") {
			return fmt.Errorf("WASM entrypoint must be a relative .wasm path")
		}
		hash, err := hex.DecodeString(p.SHA256)
		if err != nil || len(hash) != 32 {
			return fmt.Errorf("WASM plugin needs a SHA-256 checksum")
		}
		seen := map[string]bool{}
		for _, permission := range p.Permissions {
			if permission != PluginPermissionUI && permission != PluginPermissionKV {
				return fmt.Errorf("unsupported plugin permission %q", permission)
			}
			if seen[permission] {
				return fmt.Errorf("duplicate plugin permission %q", permission)
			}
			seen[permission] = true
		}
	default:
		return fmt.Errorf("unsupported plugin runtime %q", p.Runtime)
	}
	return nil
}

// DisplayName returns the plugin's name or ID.
func (p Plugin) DisplayName() string {
	if strings.TrimSpace(p.Name) != "" {
		return p.Name
	}
	return p.ID
}

// Matches searches plugin metadata without sharing the host vault's query.
func (p Plugin) Matches(query string) bool {
	text := strings.ToLower(strings.Join([]string{p.ID, p.Name, p.Description, p.Author, p.Version, p.RuntimeKind()}, " "))
	for _, word := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}
