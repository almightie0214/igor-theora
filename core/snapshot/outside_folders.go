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

// Scope is what a backup takes of a checkout.
type Scope struct {
	Tracked []string // what its index holds, and the submodules that its submodules hold
	Modules []string // the submodules among them
	// Excludes are the folders that are left out: what Git ignores, and repositories that are not the project's, as
	// Repo.Project says.
	Excludes []string
}

// ScopeOf finds it, and leaves out what exclude names too. Reading an index runs no program of a repository, whoever wrote
// its settings.
func ScopeOf(ctx context.Context, dir string, exclude ...string) (s Scope, err error) {
	if s.Tracked, s.Modules, err = trackedFiles(ctx, dir); err == nil {
		s.Excludes, err = outsideFolders(ctx, dir, s.Tracked, exclude)
	}
	return s, err
}

func trackedFiles(ctx context.Context, dir string) (files, all []string, err error) {
	files, modules, err := indexed(ctx, dir, "")
	if err != nil {
		return nil, nil, err
	}
	all = slices.Clone(modules)
	seen := map[string]bool{}
	for len(modules) > 0 {
		name := modules[0]
		modules = modules[1:]
		sub, err := gitops.PhysicalPath(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil || seen[sub] { // A link there may lead round in a circle.
			continue
		}
		seen[sub] = true
		if _, err := os.Stat(filepath.Join(sub, ".gitmodules")); err != nil {
			continue
		}
		_, inner, err := indexed(ctx, sub, name+"/")
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if err == nil { // Of one that Git does not open, the backup leaves out what is inside, as it tells the person.
			files, modules, all = append(files, inner...), append(modules, inner...), append(all, inner...)
		}
	}
	return files, all, nil
}

// indexed lists what an index holds, and which of it are submodules, with a prefix to their names.
func indexed(ctx context.Context, dir, prefix string) (files, modules []string, err error) {
	out, err := readWorktreeGit(ctx, dir, nil, "ls-files", "--stage", "-z")
	for line := range strings.SplitSeq(string(out), "\x00") {
		facts, name, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		files = append(files, prefix+name)
		if strings.HasPrefix(facts, "160000 ") {
			modules = append(modules, prefix+name)
		}
	}
	return files, modules, err
}

// outsideFolders asks about directories before descending. A directory containing only
// ignored files can itself be unignored, so ls-files --directory is ambiguous.
func outsideFolders(ctx context.Context, dir string, tracked, exclude []string) ([]string, error) {
	root, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	indexed := foldersOf(slices.Values(tracked))
	excludes := slices.Clone(exclude)
	pruned := map[string]bool{}
	for _, name := range exclude {
		pruned[pathKey(filepath.ToSlash(filepath.Clean(name)))] = true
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
			if skipped[name] && !indexed[pathKey(name)] {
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
		if apart(parent, entries, indexed) {
			excluded = append(excluded, parent)
			continue
		}
		for _, d := range entries {
			if strings.EqualFold(d.Name(), ".git") {
				continue
			}
			name := path.Join(parent, d.Name())
			if pruned[pathKey(name)] {
				continue
			}
			junction, err := fileio.IsJunction(filepath.Join(root.Name(), parent), d)
			if err != nil {
				return nil, nil, err
			}
			if junction || ignored[parent] && !indexed[pathKey(name)] {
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
	cmd, err := gitops.ProjectCommand(ctx, dir, append([]string{"--no-optional-locks"}, args...)...)
	if err != nil {
		return nil, err
	}
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.Output()
	if e, ok := errors.AsType[*exec.ExitError](err); ok {
		return out, gitops.CommandError(args, err, e.Stderr)
	}
	return out, err
}
