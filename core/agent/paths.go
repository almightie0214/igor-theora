package agent

import (
	"errors"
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

func outsideRead(tool, path string) bool {
	return !isWrite(tool) && filepath.IsAbs(path)
}

func outsideDenied(spec Spec, name string) error {
	if spec.OutsideReadOff {
		return pathDenial("outside reads are unavailable")
	}
	real, err := resolveExisting(name, 0)
	if err != nil {
		return err
	}
	for _, denied := range spec.ReadDeny {
		base, err := filepath.Abs(denied)
		if err != nil {
			return err
		}
		base, err = resolveExisting(base, 0)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(base, real)
		within := err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
		if !within {
			within, err = sameAncestor(base, real)
			if err != nil {
				return err
			}
		}
		if within {
			return pathDenial("secret directory reads are denied")
		}
	}
	return nil
}

// Different volume/path spellings can still name the same directory. Compare
// filesystem identities when lexical containment could not establish ownership.
func sameAncestor(base, name string) (bool, error) {
	root, err := os.Stat(base)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for {
		info, err := os.Stat(name)
		if err != nil && !os.IsNotExist(err) {
			return false, err
		}
		if err == nil && os.SameFile(root, info) {
			return true, nil
		}
		parent := filepath.Dir(name)
		if parent == name {
			return false, nil
		}
		name = parent
	}
}

// Open the resolved volume, not the listing directory: links may cross volumes.
func outsideReadPath(spec Spec, name string) (*os.Root, string, error) {
	if err := outsideDenied(spec, name); err != nil {
		return nil, "", err
	}
	real, err := resolveExisting(name, 0)
	if err != nil {
		return nil, "", err
	}
	volume := filepath.VolumeName(real) + string(filepath.Separator)
	path, err := filepath.Rel(volume, real)
	if err != nil {
		return nil, "", err
	}
	root, err := os.OpenRoot(volume)
	return root, path, err
}

func outsideFileTool(spec Spec, args toolArguments, name string, budget int) (output, path string, err error) {
	path = args.Path
	defer func() {
		if err != nil {
			err = fmt.Errorf("%s %q: %w", name, args.Path, err)
		}
	}()
	root, rel, err := outsideReadPath(spec, args.Path)
	if err != nil {
		return "", path, err
	}
	defer root.Close()
	if name == "read_file" {
		output, err = readTool(root, rel, args.Path, args.Offset, args.Limit, budget)
	} else {
		output, err = listTool(root, rel, false)
		if err == nil {
			output = args.Path + ":\n" + output
		}
	}
	return output, path, err
}

// Parent names let the next call correct a missing path instead of guessing.
func missingPath(spec Spec, requested, rel string) error {
	text := "not found: " + jsonString(strings.ToValidUTF8(requested, "\uFFFD"))
	for dir := filepath.Dir(rel); ; {
		names, err := missingDirNames(spec, requested, dir)
		if err == nil {
			prefix := ""
			if isTempPath(requested) {
				prefix = "{tmp}/"
			}
			label := dirText(prefix, dir)
			if filepath.IsAbs(requested) {
				label = dir
			}
			return errors.New(text + "; " + jsonString(label) + " has " + jsonNames(names))
		}
		if parent := filepath.Dir(dir); parent != dir {
			dir = parent
			continue
		}
		return errors.New(text)
	}
}

func missingDirNames(spec Spec, requested, dir string) ([]string, error) {
	base := spec.Worktree
	var root *os.Root
	var err error
	if filepath.IsAbs(requested) {
		root, dir, err = outsideReadPath(spec, dir)
	} else {
		if isTempPath(requested) {
			base, err = runTempBase(spec)
			if err != nil {
				return nil, err
			}
		}
		root, err = os.OpenRoot(base)
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return dirNames(root, dir, !filepath.IsAbs(requested))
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
	parent, leaf := filepath.Dir(name), filepath.Base(name)
	// Resolve links before parent segments: lexical Clean changes link/..'s target.
	if cut := strings.LastIndexAny(name, string(filepath.Separator)+"/"); cut > len(filepath.VolumeName(name)) {
		parent, leaf = name[:cut], name[cut+1:]
	}
	if parent == name {
		return name, nil
	}
	parent, err := resolveExisting(parent, links)
	if err != nil {
		return "", err
	}
	name = filepath.Join(parent, leaf)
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
		target = parent + string(filepath.Separator) + target
	}
	return resolveExisting(target, links+1)
}
