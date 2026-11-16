//go:build wasip1 && wasm

package main

import (
	"context"

	markdownpreview "netcatty/plugins/markdown-preview"
	"netcatty/sdk/plugin"
)

var engine = markdownpreview.New()

func main() {}

//go:wasmexport netcatty_call
func call() int32 {
	return plugin.HandleCall(func(method string, params map[string]any) (any, error) {
		return engine.Call(context.Background(), method, params)
	})
}
