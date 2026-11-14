//go:build !linux && !darwin && !windows

package store

func decryptLegacyBlob([]byte) (string, bool) { return "", false }
