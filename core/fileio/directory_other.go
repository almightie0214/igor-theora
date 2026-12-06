//go:build !windows

package fileio

import "os"

func createPrivateDirectory(dir string) error { return os.Mkdir(dir, 0700) }
