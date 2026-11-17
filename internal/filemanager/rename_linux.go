package filemanager

import "golang.org/x/sys/unix"

func renameExclusive(old, name string) error {
	return unix.Renameat2(unix.AT_FDCWD, old, unix.AT_FDCWD, name, unix.RENAME_NOREPLACE)
}
