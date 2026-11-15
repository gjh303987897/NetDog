package app

import (
	"strings"
	"testing"

	"netcatty/internal/ai"
)

func TestExecuteAgentHostList(t *testing.T) {
	app := newTestApp()
	result := app.executeAgentTool(ai.ToolCall{Function: ai.FunctionCall{Name: "hosts.list"}})
	if !strings.Contains(result, "edge-1") || !strings.Contains(result, "Edge Gateway") {
		t.Fatalf("result = %s", result)
	}
}

func TestExecuteAgentTerminalReadWithoutSession(t *testing.T) {
	app := New()
	result := app.executeAgentTool(ai.ToolCall{Function: ai.FunctionCall{Name: "terminal.read"}})
	if result != "no active terminal" {
		t.Fatalf("result = %q", result)
	}
}
