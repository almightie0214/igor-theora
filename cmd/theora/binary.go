package main

import (
	"os"
	"path/filepath"
)

func binaryEntry() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(path)
}
