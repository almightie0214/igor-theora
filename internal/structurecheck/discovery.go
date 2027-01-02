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

// Discover reads the Go sources, and the screens, their styles and the language tables, in list order. The list excludes descendants of directory symlinks.
// Reads go through an os.Root so that no folder above root is opened: a
// sandbox account may not list the drive root, and a source link must not
// leave root anyway.
func Discover(root string, paths []string) (sources, texts []Source, err error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, nil, &DiscoveryError{Op: "open root", Err: err}
	}
	defer dir.Close()
	for _, path := range paths {
		isGo := filepath.Ext(path) == ".go"
		if !isGo && !isScreenSource(path) && !isStyle(path) && !isTextTable(path) {
			continue
		}
		contents, regular, err := readRegularSource(dir, path)
		if err != nil {
			return sources, texts, err
		}
		source := Source{Path: path, Test: strings.HasSuffix(path, "_test.go"), Bytes: contents}
		if regular && isGo {
			sources = append(sources, source)
		} else if regular {
			texts = append(texts, source)
		}
	}
	return sources, texts, nil
}

func readRegularSource(root *os.Root, relative string) ([]byte, bool, error) {
	name := filepath.FromSlash(relative)
	if !filepath.IsLocal(name) {
		return nil, false, &DiscoveryError{Op: "validate relative path", Err: fmt.Errorf("path is not local")}
	}
	// Stat follows a source link and fails when its target is outside root.
	info, err := root.Stat(name)
	if err != nil {
		return nil, false, &DiscoveryError{Path: relative, Op: "stat source", Err: err}
	}
	if !info.Mode().IsRegular() {
		return nil, false, nil
	}
	contents, err := root.ReadFile(name)
	if err != nil {
		return nil, false, &DiscoveryError{Path: relative, Op: "read source", Err: err}
	}
	return contents, true, nil
}
