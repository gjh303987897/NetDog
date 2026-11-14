package app

import "testing"

func TestValidatePluginNode(t *testing.T) {
	root := &pluginNode{Type: "column", Children: []*pluginNode{
		{Type: "text", Text: "Hello"},
		{Type: "button", Text: "Run", Event: "run"},
	}}
	count, err := validatePluginNode(root, 0)
	if err != nil || count != 3 {
		t.Fatalf("count=%d err=%v", count, err)
	}
}

func TestValidatePluginNodeRejects(t *testing.T) {
	for _, node := range []*pluginNode{
		{Type: "unknown"},
		{Type: "text"},
		{Type: "button", Text: "Run"},
	} {
		if _, err := validatePluginNode(node, 0); err == nil {
			t.Fatalf("node accepted: %+v", node)
		}
	}
}
