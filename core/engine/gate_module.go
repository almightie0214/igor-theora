package engine

import (
	"os"
	"path/filepath"
	"strings"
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
	dir := filepath.Join(root, filepath.FromSlash(pkg))
	if !rootModulePath(root, dir) {
		return false
	}
	for ; dir != root; dir = filepath.Dir(dir) {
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

// vendor 아래는 go.mod가 없어도 import identity가 달라 루트 상대 결과 키를 쓸 수 없다.
func rootModulePath(root, dir string) bool {
	for dir != root {
		if filepath.Dir(dir) == dir || strings.EqualFold(filepath.Base(dir), "vendor") {
			return false
		}
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); !os.IsNotExist(err) {
			return false
		}
		dir = filepath.Dir(dir)
	}
	return true
}
