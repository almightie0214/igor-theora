package conversation

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// Find the spelling on disk without following a link at the leaf.
func turnEntryPath(parent, name string) (string, error) {
	path := filepath.Join(parent, name)
	if strings.ContainsAny(name, "*?") {
		return "", &os.PathError{Op: "stat", Path: path, Err: os.ErrInvalid}
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	var entry windows.Win32finddata
	h, err := windows.FindFirstFile(p, &entry)
	if errors.Is(err, os.ErrNotExist) {
		return path, nil
	}
	if err != nil {
		return "", &os.PathError{Op: "stat", Path: path, Err: err}
	}
	return filepath.Join(parent, windows.UTF16ToString(entry.FileName[:])), windows.FindClose(h)
}
