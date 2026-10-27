package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type pathDenial string

func (e pathDenial) Error() string { return string(e) }

// Root operations also reject escapes if a directory changes after this check.
func checkedPath(worktree, name string) (*os.Root, string, error) {
	if err := pathSyntax(name); err != nil {
		return nil, "", err
	}
	base, err := filepath.Abs(worktree)
	if err != nil {
		return nil, "", fmt.Errorf("resolve worktree: %w", err)
	}
	base, err = resolveExisting(base, 0)
	if err != nil {
		return nil, "", err
	}
	target := filepath.Join(base, filepath.FromSlash(strings.ReplaceAll(name, "\\", "/")))
	resolved, err := resolveExisting(target, 0)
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

func checkFileWrite(spec Spec, path, name string) error {
	if !isWrite(name) {
		return nil
	}
	if spec.Role == "librarian" && !wikiWritable(filepath.ToSlash(path)) {
		return pathDenial("librarian may only write under docs/wiki outside human/")
	}
	if spec.Role == "checker" {
		return pathDenial("checker may only write under {tmp}")
	}
	if spec.Locked != nil && spec.Locked(filepath.ToSlash(path)) {
		if spec.Lane {
			return pathDenial(path + " is outside this lane's paths")
		}
		return pathDenial(path + " is owned by an open lane")
	}
	return nil
}

func CheckLanePaths(paths []string) error {
	for _, path := range paths {
		if isTempPath(path) {
			return pathDenial("lane paths must not use {tmp}")
		}
		if err := pathSyntax(path); err != nil {
			return err
		}
	}
	return nil
}

func isTempPath(name string) bool {
	return name == "{tmp}" || strings.HasPrefix(name, "{tmp}/")
}

func runTempBase(spec Spec) (string, error) {
	if spec.Role != "implementer" && spec.Role != "checker" {
		return "", fmt.Errorf("{tmp} is only available to implementer and checker")
	}
	if spec.TempDir == "" {
		return "", fmt.Errorf("run temp directory is unavailable")
	}
	return filepath.Abs(spec.TempDir)
}

func expandTempArgs(spec Spec, argv []string) ([]string, error) {
	expanded := append([]string(nil), argv...)
	for i, arg := range expanded {
		if arg == "{tools}" || strings.HasPrefix(arg, "{tools}/") {
			path, err := expandAssetArg(spec, arg)
			if err != nil {
				return nil, err
			}
			expanded[i] = path
		} else if isTempPath(arg) {
			base, err := runTempBase(spec)
			if err != nil {
				return nil, err
			}
			expanded[i] = base + strings.TrimPrefix(arg, "{tmp}")
		}
	}
	return expanded, nil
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

func resolveExisting(name string, links int) (string, error) {
	if links > 255 {
		return "", fmt.Errorf("too many directory links")
	}
	parent := filepath.Dir(name)
	if parent == name {
		return name, nil
	}
	parent, err := resolveExisting(parent, links)
	if err != nil {
		return "", err
	}
	name = filepath.Join(parent, filepath.Base(name))
	info, err := os.Lstat(name)
	if os.IsNotExist(err) {
		return name, nil
	}
	if err != nil {
		return "", fmt.Errorf("inspect path: %w", err)
	}
	// Directory junctions report ModeIrregular rather than ModeSymlink.
	if info.Mode()&(os.ModeSymlink|os.ModeIrregular) == 0 {
		return name, nil
	}
	target, err := os.Readlink(name)
	if err != nil {
		return "", fmt.Errorf("resolve link: %w", err)
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(parent, target)
	}
	return resolveExisting(target, links+1)
}
