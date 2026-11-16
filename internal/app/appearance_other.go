//go:build !darwin

package app

func nativeLiquidGlassAvailable() bool { return false }
