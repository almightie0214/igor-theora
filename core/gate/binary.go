package gate

import (
	"errors"
	"os"
	"path/filepath"
)

// BinaryWithin validates and resolves an executable file inside dir.
func BinaryWithin(dir, path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("runtime binary path must be absolute")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(dir, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", errors.New("binary path must be inside runtime")
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	rel, err = filepath.Rel(dir, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", errors.New("binary target must be inside runtime")
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("runtime binary must be a file")
	}
	return path, nil
}
