// Package markdownpreview implements the default Markdown document plugin.
// It receives content from the host; it never opens files or network resources.
package markdownpreview

import (
	"context"
	"fmt"
	"unicode/utf8"

	"netcatty/sdk/plugin"
)

type Engine struct{}

func New() *Engine { return &Engine{} }

func (*Engine) Call(_ context.Context, method string, params map[string]any) (any, error) {
	switch method {
	case "view.get":
		return plugin.Node{Type: "text", Text: "markdown-preview"}, nil
	case "document.preview":
		text, _ := params["text"].(string)
		if len(text) > plugin.MaxText || !utf8.ValidString(text) {
			return nil, fmt.Errorf("document must be UTF-8 and at most 256 KiB")
		}
		return plugin.Node{Type: "markdown", Text: text}, nil
	case "terminal.snapshot":
		text, _ := params["text"].(string)
		return previewCat(text), nil
	}
	return nil, fmt.Errorf("unsupported built-in method")
}
