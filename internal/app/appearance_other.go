//go:build !darwin || ios

package app

func nativeLiquidGlassAvailable() bool { return false }
