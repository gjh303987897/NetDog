package filemanager

import "golang.org/x/sys/windows"

func renameExclusive(old, name string) error {
	from, err := windows.UTF16PtrFromString(old)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	// No MOVEFILE_REPLACE_EXISTING: collisions must remain failures.
	return windows.MoveFileEx(from, to, 0)
}
