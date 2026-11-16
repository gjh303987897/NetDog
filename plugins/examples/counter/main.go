//go:build wasip1 && wasm

package main

import (
	"encoding/json"
	"fmt"

	"netcatty/sdk/plugin"
)

func main() {}

//go:wasmexport netcatty_call
func call() int32 {
	return plugin.Handle(func(req plugin.Request) (any, error) {
		switch req.Method {
		case "view.get":
			var count int
			if err := plugin.CallHost("storage.get", map[string]any{"key": "count"}, &count); err != nil {
				return nil, err
			}
			return plugin.Node{Type: "column", Children: []plugin.Node{
				{Type: "text", Text: fmt.Sprintf("WASM counter: %d", count)},
				{Type: "button", Text: "Increment counter", Event: "increment"},
			}}, nil
		case "view.event":
			var event struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(req.Params, &event); err != nil {
				return nil, err
			}
			if event.ID != "increment" {
				return nil, fmt.Errorf("unknown event %q", event.ID)
			}
			var count int
			if err := plugin.CallHost("storage.get", map[string]any{"key": "count"}, &count); err != nil {
				return nil, err
			}
			return true, plugin.CallHost("storage.set", map[string]any{"key": "count", "value": count + 1}, nil)
		default:
			return nil, fmt.Errorf("unknown method %q", req.Method)
		}
	})
}
