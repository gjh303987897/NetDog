package domain

import "strings"

// Plugin describes an installed process plugin.
type Plugin struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version,omitempty"`
	Description string   `json:"description,omitempty"`
	Command     string   `json:"command"`
	Args        []string `json:"args,omitempty"`
	Enabled     bool     `json:"enabled"`
}

// DisplayName returns the plugin's name or ID.
func (p Plugin) DisplayName() string {
	if strings.TrimSpace(p.Name) != "" {
		return p.Name
	}
	return p.ID
}
