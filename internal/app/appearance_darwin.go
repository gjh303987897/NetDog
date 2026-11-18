//go:build !ios

package app

import "github.com/ebitengine/purego/objc"

// Called on MyGo's ready/main path after it loads AppKit. Checking the
// class matches the backend's own capability check without OS version
// strings, subprocesses or a cgo dependency.
func nativeLiquidGlassAvailable() bool {
	return objc.GetClass("NSGlassEffectView") != 0
}
