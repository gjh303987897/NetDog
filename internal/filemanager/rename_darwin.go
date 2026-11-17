package filemanager

import "golang.org/x/sys/unix"

func renameExclusive(old, name string) error {
	return unix.RenamexNp(old, name, unix.RENAME_EXCL)
}
