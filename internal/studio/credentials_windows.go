package studio

import (
	"golang.org/x/sys/windows"
	"unsafe"
)

// DPAPI binds ciphertext to the server's Windows logon identity, without a
// plaintext key in configuration, SQLite, or a child process environment.
func protectCredential(value []byte) ([]byte, error) {
	in := windows.DataBlob{Size: uint32(len(value)), Data: &value[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, ErrUnavailable
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, int(out.Size))...), nil
}
