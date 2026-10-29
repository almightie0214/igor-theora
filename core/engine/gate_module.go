package engine

import (
	"os"
	"path/filepath"
)

func singleGoModule(root string) bool {
	root, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	physical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	for _, start := range []string{root, physical} {
		for dir := start; ; dir = filepath.Dir(dir) {
			if _, err := os.Stat(filepath.Join(dir, "go.work")); !os.IsNotExist(err) {
				return false
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	return true
}

func rootGoPackage(root, pkg string) bool {
	root, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	physicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	for dir := filepath.Join(root, filepath.FromSlash(pkg)); dir != root; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); !os.IsNotExist(err) {
			return false
		}
		physical, err := filepath.EvalSymlinks(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !rootModulePath(physicalRoot, physical) {
			return false
		}
	}
	return true
}

func rootModulePath(root, dir string) bool {
	for dir != root {
		if filepath.Dir(dir) == dir {
			return false
		}
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); !os.IsNotExist(err) {
			return false
		}
		dir = filepath.Dir(dir)
	}
	return true
}
