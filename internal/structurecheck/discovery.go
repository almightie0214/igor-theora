package structurecheck

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Source struct {
	Path  string
	Test  bool
	Bytes []byte
}

type DiscoveryError struct {
	Path string
	Op   string
	Err  error
}

func (e *DiscoveryError) Error() string {
	if e.Path == "" {
		return fmt.Sprintf("%s: %v", e.Op, e.Err)
	}
	return fmt.Sprintf("%s %s: %v", e.Op, e.Path, e.Err)
}

func (e *DiscoveryError) Unwrap() error {
	return e.Err
}

// Discover reads worktree paths in list order. The list excludes descendants of directory symlinks.
func Discover(root string, paths []string) ([]Source, error) {
	canonicalRoot, err := canonicalDirectory(root)
	if err != nil {
		return nil, err
	}
	var sources []Source
	for _, path := range paths {
		if filepath.Ext(path) != ".go" {
			continue
		}
		contents, regular, err := readRegularSource(canonicalRoot, path)
		if err != nil {
			return sources, err
		}
		if regular {
			sources = append(sources, Source{Path: path, Test: strings.HasSuffix(path, "_test.go"), Bytes: contents})
		}
	}
	return sources, nil
}

func canonicalDirectory(root string) (string, error) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return "", &DiscoveryError{Op: "resolve root", Err: err}
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", &DiscoveryError{Op: "resolve root", Err: err}
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return "", &DiscoveryError{Op: "stat root", Err: err}
	}
	if !info.IsDir() {
		return "", &DiscoveryError{Op: "validate root", Err: fmt.Errorf("not a directory")}
	}
	return canonical, nil
}

func readRegularSource(root, relative string) ([]byte, bool, error) {
	name := filepath.FromSlash(relative)
	if !filepath.IsLocal(name) {
		return nil, false, &DiscoveryError{Op: "validate relative path", Err: fmt.Errorf("path is not local")}
	}
	path := filepath.Join(root, name)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, false, &DiscoveryError{Path: relative, Op: "lstat source", Err: err}
	}
	if info.Mode()&os.ModeSymlink != 0 {
		path, info, err = resolveSourceLink(root, path, relative)
		if err != nil {
			return nil, false, err
		}
	}
	if !info.Mode().IsRegular() {
		return nil, false, nil
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		return nil, false, &DiscoveryError{Path: relative, Op: "read source", Err: err}
	}
	return contents, true, nil
}

func resolveSourceLink(root, path, relative string) (string, os.FileInfo, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", nil, &DiscoveryError{Path: relative, Op: "resolve symlink", Err: err}
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", nil, &DiscoveryError{Path: relative, Op: "stat symlink target", Err: err}
	}
	if !info.IsDir() && !pathWithinRoot(root, resolved) {
		return "", nil, &DiscoveryError{Path: relative, Op: "validate symlink", Err: fmt.Errorf("target is outside root")}
	}
	return resolved, info, nil
}

func pathWithinRoot(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(relative)
}
