//go:build wasip1 && wasm

package main

import (
	"context"

	ffmpeglog "netdog/plugins/ffmpeg-log"
	"netdog/sdk/plugin"
)

var engine = ffmpeglog.New()

func main() {}

//go:wasmexport netdog_call
func call() int32 {
	return plugin.HandleCall(func(method string, params map[string]any) (any, error) {
		return engine.Call(context.Background(), method, params)
	})
}
