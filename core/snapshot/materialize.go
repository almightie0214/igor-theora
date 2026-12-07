package snapshot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/fileio"
	"maps"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// SetExportBase pins the harness-owned checkout used for ignore rules and the
// paths copied from the user's checkout. Neither comes from the candidate.
func (r *Repo) SetExportBase(dir string, local []string) {
	r.ignoreDir = dir
	r.local = make(map[string]bool, len(local))
	for _, name := range local {
		r.local[pathKey(name)] = true
	}
}

func (r *Repo) exportFiles(ctx context.Context, id string) (map[string]entry, error) {
	return r.memo.load("export "+id, func() (map[string]entry, error) { return r.listExport(ctx, id) })
}

func (r *Repo) listExport(ctx context.Context, id string) (map[string]entry, error) {
	files, err := r.tree(ctx, id)
	if err != nil {
		return nil, err
	}
	if r.ignoreDir == "" {
		return nil, errors.New("export base is not set")
	}
	var input bytes.Buffer
	for name := range files {
		if r.Excluded(name) || r.localPath(name) {
			delete(files, name)
			continue
		}
		input.WriteString("./" + name)
		input.WriteByte(0)
	}
	if input.Len() == 0 {
		return files, nil
	}
	cmd := r.command(ctx, "--work-tree="+r.ignoreDir, "check-ignore", "--no-index", "--stdin", "-z")
	cmd.Dir, cmd.Stdin = r.ignoreDir, &input
	ignored, err := cmd.Output()
	if e, ok := errors.AsType[*exec.ExitError](err); ok {
		if e.ExitCode() == 1 {
			return files, nil
		}
		return nil, fmt.Errorf("checking base ignore rules: %w: %s", err, e.Stderr)
	}
	if err != nil {
		return nil, fmt.Errorf("checking base ignore rules: %w", err)
	}
	for name := range strings.SplitSeq(string(ignored), "\x00") {
		delete(files, strings.TrimPrefix(name, "./"))
	}
	return files, nil
}

func (r *Repo) localPath(name string) bool {
	for n := pathKey(name); n != "."; n = path.Dir(n) {
		if r.local[n] {
			return true
		}
	}
	return false
}

// Materialize writes the exact snapshot (or its export set) into dir.
// The destination's Git metadata is preserved.
func (r *Repo) Materialize(ctx context.Context, id, dir string, exportOnly bool) error {
	dest := *r
	dest.work = dir
	if !exportOnly {
		return dest.Restore(ctx, id)
	}
	files, err := r.exportFiles(ctx, id)
	if err != nil {
		return err
	}
	dest.excludes = nil
	return dest.restoreTree(ctx, files)
}

// AddLocalFiles overlays only original regular files, never following a
// candidate link or replacing a candidate file at an ancestor.
func (r *Repo) AddLocalFiles(ctx context.Context, base, dir string) error {
	if len(r.local) == 0 {
		return nil
	}
	files, err := r.tree(ctx, base)
	if err != nil {
		return err
	}
	maps.DeleteFunc(files, func(name string, e entry) bool { return r.Excluded(name) || !r.local[pathKey(name)] })
	dest := *r
	dest.work = dir
	for name := range files {
		if err := localParent(dir, path.Dir(name)); err != nil {
			return err
		}
	}
	return dest.restoreFiles(ctx, nil, files)
}

func localParent(root, name string) error {
	if name == "." {
		return nil
	}
	if err := localParent(root, path.Dir(name)); err != nil {
		return err
	}
	dir := filepath.Join(root, name)
	err := os.Mkdir(dir, 0700)
	if !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(dir)
	if err == nil && info.Mode().Type() != os.ModeDir {
		return fmt.Errorf("local file parent conflicts with candidate: %s", name)
	}
	return err
}

// Build the projected tree from immutable blob IDs, without checking out
// or applying filters to any candidate bytes.
func (r *Repo) exportTree(ctx context.Context, id string) (string, error) {
	files, err := r.exportFiles(ctx, id)
	if err != nil {
		return "", err
	}
	return r.writeTree(ctx, files)
}

func (r *Repo) writeTree(ctx context.Context, files map[string]entry) (string, error) {
	dir, err := os.MkdirTemp(r.dir, "index-")
	if err != nil {
		return "", err
	}
	defer fileio.RemoveAll(dir)
	index := *r
	index.env = append(slices.Clone(r.env), "GIT_INDEX_FILE="+filepath.Join(dir, "index"))
	var entries bytes.Buffer
	for _, name := range slices.Sorted(maps.Keys(files)) {
		e := files[name]
		fmt.Fprintf(&entries, "%s %s\t%s\x00", e.mode, e.oid, name)
	}
	cmd := index.command(ctx, "update-index", "-z", "--index-info")
	cmd.Stdin = &entries
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("index export tree: %w: %s", err, out)
	}
	out, err := index.output(ctx, "write-tree")
	return strings.TrimSpace(string(out)), err
}

func (r *Repo) ExportDiff(ctx context.Context, base, candidate string) (Diff, []byte, error) {
	from, err := r.exportTree(ctx, base)
	if err != nil {
		return Diff{}, nil, err
	}
	to, err := r.exportTree(ctx, candidate)
	if err != nil {
		return Diff{}, nil, err
	}
	diff, err := r.Diff(ctx, from, to, math.MaxInt)
	if err != nil {
		return Diff{}, nil, err
	}
	metrics, err := r.output(ctx, "diff-tree", "--no-commit-id", "-r", "-p", "-U0", "-M", "-w", "--no-ext-diff", "--no-textconv", from, to, "--")
	return diff, metrics, err
}
