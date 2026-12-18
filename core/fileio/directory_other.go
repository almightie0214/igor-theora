//go:build !windows

package fileio

import "os"

func createPrivateDirectory(dir string, _ bool) error { return os.Mkdir(dir, 0700) }

func CreatePrivateDirectoryAt(parent *os.Root, name string) error {
	return parent.Mkdir(name, 0700)
}

func IsJunction(string, os.DirEntry) (bool, error) { return false, nil }
