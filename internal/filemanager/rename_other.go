//go:build !linux && !darwin && !windows

package filemanager

import "fmt"

func renameExclusive(old, name string) error {
	return fmt.Errorf("exclusive rename is not supported on this platform")
}
