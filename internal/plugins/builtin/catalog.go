// Package builtin contains trusted, application-shipped terminal extensions.
// These modules receive only explicitly supplied terminal text or document
// content; they never open files, sockets, processes or vault records.
package builtin

import (
	"context"
	"fmt"

	"netcatty/internal/domain"
	"netcatty/sdk/plugin"
)

const (
	FFmpegID   = "netcatty.ffmpeg-log"
	MarkdownID = "netcatty.markdown-preview"
	MaxText    = 256 << 10
)

func Reserved(id string) bool { return id == FFmpegID || id == MarkdownID }

func Catalog() []domain.Plugin {
	return []domain.Plugin{
		{ID: FFmpegID, Name: "ffmpeg-log", Runtime: domain.PluginRuntimeBuiltin, Version: "1.0.0", Author: "Netcatty", Enabled: true,
			Description: "Native progress cards for FFmpeg tasks in terminal sessions."},
		{ID: MarkdownID, Name: "markdown-preview", Runtime: domain.PluginRuntimeBuiltin, Version: "1.0.0", Author: "Netcatty", Enabled: true,
			Description: "Preview Markdown documents inside the current terminal session."},
	}
}

type Engine interface {
	Call(context.Context, string, map[string]any) (any, error)
}

func New(id string) (Engine, error) {
	switch id {
	case FFmpegID:
		return &ffmpegEngine{sessions: make(map[string]*FFmpegState)}, nil
	case MarkdownID:
		return markdownEngine{}, nil
	}
	return nil, fmt.Errorf("unknown built-in plugin")
}

type markdownEngine struct{}

func (markdownEngine) Call(_ context.Context, method string, params map[string]any) (any, error) {
	switch method {
	case "view.get":
		return plugin.Node{Type: "text", Text: "markdown-preview"}, nil
	case "document.preview":
		text, _ := params["text"].(string)
		if len(text) > MaxText {
			return nil, fmt.Errorf("document exceeds 256 KiB")
		}
		return plugin.Node{Type: "markdown", Text: text}, nil
	}
	return nil, fmt.Errorf("unsupported built-in method")
}
