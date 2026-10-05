package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type pathDenial string

func (e pathDenial) Error() string { return string(e) }

// checkedPath resolves aliases before access. Root operations additionally reject
// escapes if a directory changes between this check and the actual operation.
func checkedPath(worktree, name string) (*os.Root, string, error) {
	if err := pathSyntax(name); err != nil {
		return nil, "", err
	}
	base, err := filepath.EvalSymlinks(worktree)
	if err != nil {
		return nil, "", fmt.Errorf("resolve worktree: %w", err)
	}
	base, err = filepath.Abs(base)
	if err != nil {
		return nil, "", err
	}
	target := filepath.Join(base, filepath.FromSlash(strings.ReplaceAll(name, "\\", "/")))
	resolved, err := resolveExisting(target)
	if err != nil {
		return nil, "", err
	}
	rel, err := filepath.Rel(base, resolved)
	if err != nil {
		return nil, "", pathDenial("path is outside worktree")
	}
	if err = pathSyntax(rel); err != nil {
		return nil, "", err
	}
	root, err := os.OpenRoot(base)
	return root, rel, err
}

func pathSyntax(name string) error {
	normalized := strings.ReplaceAll(name, "\\", "/")
	if name == "" || strings.HasPrefix(normalized, "/") || strings.Contains(normalized, ":") {
		return pathDenial("path must be relative to worktree")
	}
	for _, part := range strings.Split(normalized, "/") {
		clean := strings.ToLower(strings.TrimRight(part, " ."))
		if part == ".." {
			return pathDenial("parent path segments are denied")
		}
		if clean == ".git" || clean == ".theora" {
			return pathDenial("reserved path is denied")
		}
	}
	return nil
}

func resolveExisting(name string) (string, error) {
	var suffix []string
	for {
		_, err := os.Lstat(name)
		if err == nil {
			target, err := filepath.EvalSymlinks(name)
			if err != nil {
				return "", fmt.Errorf("resolve path: %w", err)
			}
			for i := len(suffix) - 1; i >= 0; i-- {
				target = filepath.Join(target, suffix[i])
			}
			return target, nil
		}
		if !os.IsNotExist(err) {
			return "", fmt.Errorf("inspect path: %w", err)
		}
		parent := filepath.Dir(name)
		if parent == name {
			return "", fmt.Errorf("path has no existing parent")
		}
		suffix = append(suffix, filepath.Base(name))
		name = parent
	}
}
