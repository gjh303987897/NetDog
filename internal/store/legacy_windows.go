//go:build windows

package store

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func decryptLegacyBlob(raw []byte) (string, bool) {
	if len(raw) < 21 || raw[0] != 1 {
		return "", false
	}
	in := windows.DataBlob{Size: uint32(len(raw)), Data: &raw[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, 0, &out); err != nil {
		return "", false
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return string(unsafe.Slice(out.Data, out.Size)), true
}
