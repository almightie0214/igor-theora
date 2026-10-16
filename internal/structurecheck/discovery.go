package structurecheck

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// Source is one discovered Go source file. Path is slash-normalized and
// relative to the discovery root; Bytes are the exact contents read.
type Source struct {
	Path  string
	Test  bool
	Bytes []byte
}

// DiscoveryError identifies a filesystem or path-safety failure that prevents
// source discovery from completing.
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

// Discover reads every Go source below root except files below .git directories,
// non-root directories containing a .git entry, and the root-relative .relay and
// .theora local data directories. Directory symlinks are not followed, and file
// symlinks must resolve to regular files within root.
func Discover(root string) ([]Source, error) {
	canonicalRoot, err := canonicalDirectory(root)
	if err != nil {
		return nil, err
	}
	localRoots := []string{filepath.Join(canonicalRoot, ".relay"), filepath.Join(canonicalRoot, ".theora")}

	var sources []Source
	walkErr := filepath.WalkDir(canonicalRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return discoveryError(canonicalRoot, path, "walk", walkErr)
		}
		if entry.IsDir() {
			if path != canonicalRoot && (entry.Name() == ".git" || slices.Contains(localRoots, path)) {
				return filepath.SkipDir
			}
			if path != canonicalRoot {
				_, err := os.Lstat(filepath.Join(path, ".git"))
				if err == nil {
					return filepath.SkipDir
				}
				if !errors.Is(err, fs.ErrNotExist) {
					return discoveryError(canonicalRoot, path, "stat nested git", err)
				}
			}
			return nil
		}
		if filepath.Ext(entry.Name()) != ".go" {
			return nil
		}

		relative, err := relativePath(canonicalRoot, path)
		if err != nil {
			return err
		}
		contents, regular, err := readRegularSource(canonicalRoot, localRoots, path, relative, entry)
		if err != nil {
			return err
		}
		if regular {
			sources = append(sources, Source{
				Path:  relative,
				Test:  strings.HasSuffix(relative, "_test.go"),
				Bytes: contents,
			})
		}
		return nil
	})
	sort.Slice(sources, func(i, j int) bool {
		return sources[i].Path < sources[j].Path
	})
	return sources, walkErr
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
	return filepath.Clean(canonical), nil
}

func readRegularSource(root string, localRoots []string, path, relative string, _ fs.DirEntry) ([]byte, bool, error) {
	linkInfo, err := os.Lstat(path)
	if err != nil {
		return nil, false, &DiscoveryError{Path: relative, Op: "lstat source", Err: err}
	}

	readPath := path
	if linkInfo.Mode()&os.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, false, &DiscoveryError{Path: relative, Op: "resolve symlink", Err: err}
		}
		targetInfo, err := os.Stat(resolved)
		if err != nil {
			return nil, false, &DiscoveryError{Path: relative, Op: "stat symlink target", Err: err}
		}
		if targetInfo.IsDir() {
			return nil, false, nil
		}
		if err := validateSourceTarget(root, localRoots, resolved); err != nil {
			return nil, false, &DiscoveryError{
				Path: relative,
				Op:   "validate symlink",
				Err:  err,
			}
		}
		readPath = resolved
	}

	info, err := os.Stat(readPath)
	if err != nil {
		return nil, false, &DiscoveryError{Path: relative, Op: "stat source", Err: err}
	}
	if !info.Mode().IsRegular() {
		return nil, false, nil
	}
	contents, err := os.ReadFile(readPath)
	if err != nil {
		return nil, false, &DiscoveryError{Path: relative, Op: "read source", Err: err}
	}
	return contents, true, nil
}

func validateSourceTarget(root string, localRoots []string, target string) error {
	if !pathWithinRoot(root, target) {
		return fmt.Errorf("target is outside root")
	}
	for _, localRoot := range localRoots {
		if pathWithinRoot(localRoot, target) {
			return fmt.Errorf("target is in excluded %s directory", filepath.Base(localRoot))
		}
	}
	return nil
}

func relativePath(root, path string) (string, error) {
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return "", &DiscoveryError{Op: "make relative path", Err: err}
	}
	if relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", &DiscoveryError{Op: "validate relative path", Err: fmt.Errorf("path is outside root")}
	}
	return filepath.ToSlash(relative), nil
}

func pathWithinRoot(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func discoveryError(root, path, operation string, err error) error {
	relative, relativeErr := filepath.Rel(root, path)
	if relativeErr != nil {
		return &DiscoveryError{Op: operation, Err: err}
	}
	return &DiscoveryError{Path: filepath.ToSlash(relative), Op: operation, Err: err}
}
