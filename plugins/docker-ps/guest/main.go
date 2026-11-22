//go:build wasip1 && wasm

package main

import (
	dockerps "netdog/plugins/docker-ps"
	"netdog/sdk/plugin"
)

func main() {}

//go:wasmexport netdog_call
func call() int32 { return plugin.HandleCall(dockerps.Call) }
