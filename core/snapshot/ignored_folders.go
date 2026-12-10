package snapshot

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
)

// Ask about directories before descending. A directory containing only
// ignored files can itself be unignored, so ls-files --directory is ambiguous.
func IgnoredFolders(ctx context.Context, dir string, exclude ...string) ([]string, error) {
	root, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	tracked, err := readWorktreeGit(ctx, dir, nil, "ls-files", "-z")
	if err != nil {
		return nil, err
	}
	indexed := map[string]bool{}
	for p := range strings.SplitSeq(string(tracked), "\x00") {
		for p != "" && p != "." {
			indexed[fileio.NormalizedPath(p)] = true
			p = path.Dir(p)
		}
	}
	excludes := slices.Clone(exclude)
	pruned := map[string]bool{}
	for _, name := range exclude {
		pruned[fileio.NormalizedPath(name)] = true
	}
	ignoredDirs := map[string]bool{}
	for level := []string{"."}; len(level) > 0; {
		dirs, excluded, err := backupChildren(root, level, ignoredDirs, indexed, pruned)
		if err != nil {
			return nil, err
		}
		excludes = append(excludes, excluded...)
		if len(dirs) == 0 {
			break
		}
		skipped, err := ignoredDirectories(ctx, dir, dirs)
		if err != nil {
			return nil, err
		}
		ignoredDirs = skipped
		level = nil
		for _, name := range dirs {
			if skipped[name] && !indexed[fileio.NormalizedPath(name)] {
				excludes = append(excludes, name)
			} else {
				level = append(level, name)
			}
		}
	}
	return excludes, nil
}

func backupChildren(root *os.File, parents []string, ignored, indexed, pruned map[string]bool) (dirs, excluded []string, err error) {
	for _, parent := range parents {
		entries, err := fileio.ReadLocalDir(root, parent)
		if err != nil {
			return nil, nil, err
		}
		for _, d := range entries {
			if fileio.NormalizedPath(d.Name()) == ".git" {
				continue
			}
			name := path.Join(parent, d.Name())
			if pruned[fileio.NormalizedPath(name)] {
				continue
			}
			junction, err := fileio.IsJunction(filepath.Join(root.Name(), parent), d)
			if err != nil {
				return nil, nil, err
			}
			if junction || ignored[parent] && !indexed[fileio.NormalizedPath(name)] {
				excluded = append(excluded, name)
				continue
			}
			if d.Type() == fs.ModeDir {
				dirs = append(dirs, name)
			}
		}
	}
	return dirs, excluded, nil
}

func ignoredDirectories(ctx context.Context, dir string, dirs []string) (map[string]bool, error) {
	var input bytes.Buffer
	for _, name := range dirs {
		input.WriteString(name + "/")
		input.WriteByte(0)
	}
	ignored, err := readWorktreeGit(ctx, dir, input.Bytes(), "check-ignore", "--no-index", "-z", "--stdin")
	if e, ok := errors.AsType[*exec.ExitError](err); err != nil && (!ok || e.ExitCode() != 1) {
		return nil, err
	}
	skipped := make(map[string]bool)
	for p := range strings.SplitSeq(string(ignored), "\x00") {
		skipped[strings.TrimSuffix(p, "/")] = true
	}
	return skipped, nil
}

func readWorktreeGit(ctx context.Context, dir string, input []byte, args ...string) ([]byte, error) {
	exe, err := gitops.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, exe, append([]string{"-c", "core.fsmonitor=false", "--no-optional-locks"}, args...)...)
	cmd.Dir = dir
	cmd.Env = slices.DeleteFunc(os.Environ(), func(s string) bool { return strings.HasPrefix(strings.ToUpper(s), "GIT_") })
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.Output()
	if e, ok := errors.AsType[*exec.ExitError](err); ok {
		return out, gitops.CommandError(args, err, e.Stderr)
	}
	return out, err
}
