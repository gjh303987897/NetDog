package markdownpreview

import (
	"context"
	"strings"
	"testing"

	"netcatty/sdk/plugin"
)

func TestMarkdownDocumentAndContentBound(t *testing.T) {
	engine := New()
	text := "# Native Markdown\n\n**Ready**"
	result, err := engine.Call(context.Background(), "document.preview", map[string]any{"text": text})
	if err != nil {
		t.Fatal(err)
	}
	node, ok := result.(plugin.Node)
	if !ok || node.Type != "markdown" || node.Text != text {
		t.Fatalf("document changed: %+v", result)
	}
	if _, err := engine.Call(context.Background(), "document.preview",
		map[string]any{"text": strings.Repeat("x", plugin.MaxText+1)}); err == nil {
		t.Fatal("unbounded document accepted")
	}
}
