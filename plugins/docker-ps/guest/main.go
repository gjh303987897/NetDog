//go:build wasip1 && wasm

package main

import (
	dockerps "netcatty/plugins/docker-ps"
	"netcatty/sdk/plugin"
)

func main() {}

//go:wasmexport netcatty_call
func call() int32 { return plugin.HandleCall(dockerps.Call) }
