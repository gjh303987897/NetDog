package app

import (
	"math"
	"strings"
	"testing"
)

func TestValidatePluginNode(t *testing.T) {
	root := &pluginNode{Type: "column", Children: []*pluginNode{
		{Type: "text", Text: "Hello"},
		{Type: "button", Text: "Run", Event: "run"},
		{Type: "progress", Value: 0.5},
		{Type: "markdown", Text: "# Native document"},
	}}
	count, err := validatePluginNode(root, 0)
	if err != nil || count != 5 {
		t.Fatalf("count=%d err=%v", count, err)
	}
}

func TestValidatePluginNodeRejects(t *testing.T) {
	for _, node := range []*pluginNode{
		{Type: "unknown"},
		{Type: "text"},
		{Type: "button", Text: "Run"},
		{Type: "progress", Value: -0.1},
		{Type: "progress", Value: 1.1},
		{Type: "progress", Value: math.NaN()},
		{Type: "progress", Value: math.Inf(1)},
		{Type: "markdown", Text: strings.Repeat("x", (256<<10)+1)},
	} {
		if _, err := validatePluginNode(node, 0); err == nil {
			t.Fatalf("node accepted: %+v", node)
		}
	}
}
