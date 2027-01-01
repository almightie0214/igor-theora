package snapshot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"maps"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

// SetExportBase pins the harness-owned checkout used for ignore rules and the
// paths copied from the user's checkout. Neither comes from the candidate.
// Call it again whenever that checkout moves to another base commit.
func (r *Repo) SetExportBase(dir string, local []string) {
	if r.memo != nil {
		r.memo = newRunMemo() // export sets follow the base's ignore rules
	}
	r.ignoreDir = dir
	r.local = make(map[string]bool, len(local))
	r.pinned = &pinnedBase{known: make(map[string]bool)}
	for _, name := range local {
		key := pathKey(name)
		r.local[key] = true
		// Snapshots record copied local files although the rules ignore them.
		r.pinned.known[key] = false
		for dir := path.Dir(key); dir != "."; dir = path.Dir(dir) {
			r.pinned.known[dir+"/"] = false
		}
	}
}

// pinnedBase remembers what Git said of the pinned base, which stays put until
// SetExportBase: which work-folder paths it ignores, so a snapshot asks only
// about paths it has not seen before, and which of its files are executable.
type pinnedBase struct {
	mu          sync.Mutex
	known       map[string]bool // ignored paths: pathKey, with a trailing slash for directories
	executables []string
	listed      bool // executables holds those of the base
}

// ignored returns the names that snapshots skip under the pinned base rules.
// The check reads the base checkout's index: a file tracked in the base, and a
// directory holding one, is never skipped. Without a base nothing is skipped.
func (r *Repo) ignored(ctx context.Context, names []string, dirs bool) (map[string]bool, error) {
	c := r.pinned
	if c == nil || len(names) == 0 {
		return nil, nil
	}
	suffix := ""
	if dirs {
		suffix = "/"
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var unknown []string
	for _, name := range names {
		if _, ok := c.known[pathKey(name)+suffix]; !ok {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		matched, err := r.checkIgnore(ctx, unknown, suffix)
		if err != nil {
			return nil, err
		}
		for _, name := range unknown {
			c.known[pathKey(name)+suffix] = matched[name]
		}
	}
	skip := make(map[string]bool)
	for _, name := range names {
		if c.known[pathKey(name)+suffix] {
			skip[name] = true
		}
	}
	return skip, nil
}

// checkIgnore asks Git which names the base ignore rules match in one call.
// A directory is named with a trailing slash because the base checkout may
// not have it. The base checkout's index is read, so tracked base files and
// their directories never match: snapshots and exports keep them alike.
func (r *Repo) checkIgnore(ctx context.Context, names []string, suffix string) (map[string]bool, error) {
	var input bytes.Buffer
	query := make(map[string]string, len(names))
	for _, name := range names {
		q := "./" + name + suffix
		query[q] = name
		input.WriteString(q)
		input.WriteByte(0)
	}
	cmd := r.baseCommand(ctx, "check-ignore", "--stdin", "-z")
	cmd.Stdin = &input
	out, err := cmd.Output()
	if e, ok := errors.AsType[*exec.ExitError](err); ok {
		if e.ExitCode() == 1 {
			return nil, nil
		}
		return nil, fmt.Errorf("checking base ignore rules: %w: %s", err, e.Stderr)
	}
	if err != nil {
		return nil, fmt.Errorf("checking base ignore rules: %w", err)
	}
	matched := make(map[string]bool)
	for q := range strings.SplitSeq(string(out), "\x00") {
		if name, ok := query[q]; ok {
			matched[name] = true
		}
	}
	return matched, nil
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
	var names []string
	for name := range files {
		if r.Excluded(name) || r.localPath(name) {
			delete(files, name)
			continue
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return files, nil
	}
	matched, err := r.ignored(ctx, names, false)
	if err != nil {
		return nil, err
	}
	maps.DeleteFunc(files, func(name string, _ entry) bool { return matched[name] })
	if runtime.GOOS == "windows" {
		if err := r.exportModes(ctx, files); err != nil {
			return nil, err
		}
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
	return r.memo.tree(id, func() (string, error) {
		files, err := r.exportFiles(ctx, id)
		if err != nil {
			return "", err
		}
		return r.writeTree(ctx, files)
	})
}

func (r *Repo) writeTree(ctx context.Context, layers ...map[string]entry) (tree string, err error) {
	dir, err := os.MkdirTemp(r.dir, "index-")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(dir)) }()
	index := *r
	index.env = append(slices.Clone(r.env), "GIT_INDEX_FILE="+filepath.Join(dir, "index"))
	var entries bytes.Buffer
	for _, files := range layers {
		for _, name := range slices.Sorted(maps.Keys(files)) {
			e := files[name]
			fmt.Fprintf(&entries, "%s %s\t%s\x00", e.mode, e.oid, name)
		}
	}
	cmd := index.command(ctx, "update-index", "--replace", "-z", "--index-info")
	cmd.Stdin = &entries
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("git update-index (export tree): %w: %s", err, out)
	}
	out, err := index.output(ctx, "write-tree")
	return strings.TrimSpace(string(out)), err
}

// ExportPatch compares the same projected trees as ExportDiff without rename pairing.
func (r *Repo) ExportPatch(ctx context.Context, base, candidate string) (patch []byte, err error) {
	release, err := r.HoldObjects(ctx) // nothing refers to the two trees
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, release()) }()
	from, err := r.exportTree(ctx, base)
	if err != nil {
		return nil, err
	}
	to, err := r.exportTree(ctx, candidate)
	if err != nil {
		return nil, err
	}
	return r.output(ctx, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--binary", "--full-index", from, to, "--")
}

func (r *Repo) ExportDiff(ctx context.Context, base, candidate string) (result Diff, err error) {
	release, err := r.HoldObjects(ctx)
	if err != nil {
		return Diff{}, err
	}
	defer func() { err = errors.Join(err, release()) }()
	from, err := r.exportTree(ctx, base)
	if err != nil {
		return Diff{}, err
	}
	to, err := r.exportTree(ctx, candidate)
	if err != nil {
		return Diff{}, err
	}
	return r.Diff(ctx, from, to, math.MaxInt)
}

// Windows checkouts cannot represent the executable bit. Apply the same
// base-index modes to both review trees that git add retains when applying changes.
func (r *Repo) exportModes(ctx context.Context, files map[string]entry) error {
	executables, err := r.baseExecutables(ctx)
	for _, path := range executables {
		if f, ok := files[path]; ok && f.mode == "100644" {
			f.mode = "100755"
			files[path] = f
		}
	}
	return err
}

func (r *Repo) baseExecutables(ctx context.Context) ([]string, error) {
	c := r.pinned
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.listed {
		return c.executables, nil
	}
	raw, err := r.baseCommand(ctx, "ls-files", "--stage", "-z").Output()
	if err != nil {
		return nil, lang.Errorf("기준 파일 모드 읽기 실패: %w", err)
	}
	for row := range strings.SplitSeq(string(raw), "\x00") {
		if strings.HasPrefix(row, "100755 ") {
			_, path, _ := strings.Cut(row, "\t")
			c.executables = append(c.executables, path)
		}
	}
	c.listed = true
	return c.executables, nil
}
