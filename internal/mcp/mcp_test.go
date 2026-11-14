package mcp

import (
	"encoding/json"
	"testing"
)

func TestInitializeAndList(t *testing.T) {
	result, err := handle(discovery{}, request{Method: "initialize"})
	if err != nil {
		t.Fatal(err)
	}
	if result.(map[string]any)["protocolVersion"] == "" {
		t.Fatal("missing protocol version")
	}
	result, err = handle(discovery{}, request{Method: "tools/list"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.(map[string]any)["tools"].([]map[string]any)) != len(tools) {
		t.Fatal("tool list mismatch")
	}
}

func TestToolSchema(t *testing.T) {
	data, err := json.Marshal(tools)
	if err != nil || len(data) == 0 {
		t.Fatal(err)
	}
}
