//go:build !linux || android

package app

func localShellDirectory(string) string { return "" }
