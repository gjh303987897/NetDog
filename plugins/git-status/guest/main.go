//go:build wasip1 && wasm

package main

import (
	gitstatus "netdog/plugins/git-status"
	"netdog/sdk/plugin"
)

func main() {}

//go:wasmexport netdog_call
func call() int32 { return plugin.HandleCall(gitstatus.Call) }
