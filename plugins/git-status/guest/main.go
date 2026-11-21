//go:build wasip1 && wasm

package main

import (
	gitstatus "netcatty/plugins/git-status"
	"netcatty/sdk/plugin"
)

func main() {}

//go:wasmexport netcatty_call
func call() int32 { return plugin.HandleCall(gitstatus.Call) }
