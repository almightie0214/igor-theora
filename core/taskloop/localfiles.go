package taskloop

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// Record the pinned checkout before adding local files. A base entry wins
// even if the target index now calls the same path untracked and ignored.
func (r *run) checkoutPaths(work *os.Root) (map[string]bool, error) {
	dirs := make(map[string]bool)
	err := fs.WalkDir(work.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if r.store.Excluded(name) {
			if fileio.NormalizedPath(d.Name()) != ".git" {
				if err := work.RemoveAll(name); err != nil {
					return err
				}
			}
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		dirs[fileio.NormalizedPath(name)] = d.Type() == fs.ModeDir
		return nil
	})
	return dirs, err
}

func (r *run) prepareLocalFiles(ctx context.Context, work *os.Root) error {
	base, err := r.checkoutPaths(work)
	if err != nil {
		return err
	}
	inside, err := r.git.run(ctx, r.task.Repo, nil, "rev-parse", "--is-inside-work-tree")
	if err != nil || strings.TrimSpace(string(inside)) != "true" {
		return err
	}
	index, err := r.git.indexEntries(ctx, r.task.Repo)
	if err != nil {
		return err
	}
	source, err := os.Open(r.task.Repo)
	if err != nil {
		return err
	}
	defer source.Close()
	for dirs := []string{"."}; len(dirs) > 0; {
		candidates, err := r.localCandidates(source, dirs, index, base)
		if err != nil {
			return err
		}
		ignored, err := r.git.ignoredPaths(ctx, r.task.Repo, candidates)
		if err != nil {
			return err
		}
		dirs = nil
		for name, dir := range candidates {
			switch {
			case dir && !ignored[name]:
				dirs = append(dirs, name)
			case !dir && ignored[name]:
				if err := copyLocalFile(source, work, name, base); err != nil {
					return err
				}
				r.localFiles = append(r.localFiles, name)
			}
		}
	}
	return nil
}

// A gitlink belongs to another repository. An indexed ordinary file can
// instead be a working directory now, with ignored files of its own.
func (g localGit) indexEntries(ctx context.Context, repo string) (map[string]bool, error) {
	out, err := g.run(ctx, repo, nil, "ls-files", "--stage", "-z")
	if err != nil {
		return nil, err
	}
	gitlinks := make(map[string]bool)
	for row := range strings.SplitSeq(string(out), "\x00") {
		if header, name, ok := strings.Cut(row, "\t"); ok {
			gitlinks[fileio.NormalizedPath(name)] = strings.HasPrefix(header, "160000 ")
		}
	}
	return gitlinks, nil
}

// Ask Git about each directory before reading its children. Git for Windows
// can traverse junctions when told to enumerate the whole tree itself.
func (r *run) localCandidates(source *os.File, dirs []string, index, base map[string]bool) (map[string]bool, error) {
	candidates := make(map[string]bool)
	for _, dir := range dirs {
		entries, err := readLocalDir(source, dir)
		if err != nil {
			return nil, err
		}
		for _, d := range entries {
			if d.Type() != fs.ModeDir && !d.Type().IsRegular() {
				continue
			}
			name := path.Join(dir, d.Name())
			key := fileio.NormalizedPath(name)
			gitlink, tracked := index[key]
			baseDir, exists := base[key]
			if gitlink || r.store.Excluded(name) {
				continue
			}
			if (exists && !baseDir) || (!d.IsDir() && (tracked || exists)) {
				continue
			}
			candidates[name] = d.IsDir()
		}
	}
	return candidates, nil
}

func (g localGit) ignoredPaths(ctx context.Context, repo string, candidates map[string]bool) (map[string]bool, error) {
	if len(candidates) == 0 {
		return nil, nil
	}
	var input bytes.Buffer
	for name := range candidates {
		input.WriteString(name)
		input.WriteByte(0)
	}
	out, err := g.run(ctx, repo, input.Bytes(), "check-ignore", "--no-index", "-z", "--stdin")
	if e, ok := errors.AsType[*exec.ExitError](err); ok && e.ExitCode() == 1 {
		return nil, nil // No matching path.
	}
	if err != nil {
		return nil, err
	}
	ignored := make(map[string]bool)
	for name := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		ignored[name] = true
	}
	return ignored, nil
}

func readLocalDir(source *os.File, dir string) ([]fs.DirEntry, error) {
	if dir == "." {
		return source.ReadDir(-1)
	}
	f, err := openLocal(source, dir, true)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.ReadDir(-1)
}

func copyLocalFile(source *os.File, work *os.Root, name string, dirs map[string]bool) error {
	in, err := openLocal(source, name, false)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return &os.PathError{Op: "copy local file", Path: name, Err: fs.ErrInvalid}
	}
	if err := makeLocalParent(work, path.Dir(name), dirs); err != nil {
		return err
	}
	out, err := work.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600|(info.Mode().Perm()&0100))
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

func makeLocalParent(work *os.Root, dir string, dirs map[string]bool) error {
	key := fileio.NormalizedPath(dir)
	if dirs[key] {
		return nil
	}
	if err := makeLocalParent(work, path.Dir(dir), dirs); err != nil {
		return err
	}
	// EEXIST here means an unrecognized alias for an existing checkout path.
	if err := work.Mkdir(dir, 0700); err != nil {
		return err
	}
	dirs[key] = true
	return nil
}
