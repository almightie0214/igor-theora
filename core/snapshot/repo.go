// Package snapshot records an implementer's files in a separate, harness-owned
// bare Git repository. A Repo serializes Snapshot and Restore.
package snapshot

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
)

type Repo struct {
	mu                  *sync.Mutex // Copies used for temporary Git environments share this lock.
	work, dir, git, ref string
	env                 []string
	ignoreDir           string
	local               map[string]bool
	ignores             *baseIgnores // nil until SetExportBase
	excludes            map[string]bool
	held                map[string]bool // set by Project
	memo                *runMemo
	known               *storeMemo // shared by the copies of one Open
}

// runMemo keeps one run's export listings and trees. Snapshot ids are
// immutable and the export base stays put for the run, so each is computed once.
type runMemo struct {
	mu    sync.Mutex
	lists map[string]map[string]entry
	trees map[string]string
}

// ForRun returns a copy that lists each snapshot's export set at most once. Use
// it for one gate or catch-up run only: ignore rules may change between runs.
func (r *Repo) ForRun() *Repo {
	c := *r
	c.memo = newRunMemo()
	return &c
}

func newRunMemo() *runMemo {
	return &runMemo{lists: map[string]map[string]entry{}, trees: map[string]string{}}
}

func (m *runMemo) load(key string, list func() (map[string]entry, error)) (map[string]entry, error) {
	if m == nil {
		return list()
	}
	m.mu.Lock()
	files, ok := m.lists[key]
	m.mu.Unlock()
	if ok {
		return maps.Clone(files), nil
	}
	files, err := list()
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.lists[key] = maps.Clone(files)
	m.mu.Unlock()
	return files, nil
}

func (m *runMemo) tree(id string, write func() (string, error)) (string, error) {
	if m == nil {
		return write()
	}
	m.mu.Lock()
	tree, ok := m.trees[id]
	m.mu.Unlock()
	if ok {
		return tree, nil
	}
	tree, err := write()
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	m.trees[id] = tree
	m.mu.Unlock()
	return tree, nil
}

// storeMemo keeps what the store's Git already answered while one Open is in
// use. Listings and diffs are keyed by immutable object ids. The tip is the
// Open's ref, which only that Repo and its copies write: every Open names a
// ref of its own run, turn or operation. The tip is read and written under r.mu.
type storeMemo struct {
	mu    sync.Mutex
	trees map[string]map[string]entry
	order []string // listing ids, oldest first
	diffs map[[2]string][]Change
	tip   string
	read  bool // tip holds the ref's current value
}

// ponytail: the few latest listings cover a run's snapshot, its piece start
// and the base; a whole-history cache would hold every file of every snapshot.
const keptTrees = 8

func (m *storeMemo) tree(id string) (map[string]entry, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	files, ok := m.trees[id]
	return maps.Clone(files), ok
}

func (m *storeMemo) keepTree(id string, files map[string]entry) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.trees[id]; !ok {
		m.order = append(m.order, id)
		if len(m.order) > keptTrees {
			delete(m.trees, m.order[0])
			m.order = m.order[1:]
		}
	}
	m.trees[id] = maps.Clone(files)
}

func (m *storeMemo) changes(from, to string) ([]Change, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	changes, ok := m.diffs[[2]string{from, to}]
	return slices.Clone(changes), ok
}

func (m *storeMemo) keepChanges(from, to string, changes []Change) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.diffs[[2]string{from, to}] = slices.Clone(changes)
}

func (m *storeMemo) setTip(id string, read bool) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tip, m.read = id, read
}

func (m *storeMemo) currentTip() (string, bool) {
	if m == nil {
		return "", false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tip, m.read
}

// Open creates or reopens a private store. Exclusions name files or subtrees
// relative to the work directory. A .git entry is protected at every depth.
// After SetExportBase, paths the base ignore rules skip are protected too.
func Open(ctx context.Context, workDir, gitDir, ref string, excludes []string) (*Repo, error) {
	r, err := resolveRepo(workDir, gitDir)
	if err != nil {
		return nil, err
	}
	for _, name := range excludes {
		name = filepath.Clean(name)
		if !filepath.IsLocal(name) || name == "." {
			return nil, lang.Errorf("invalid exclusion %q", name)
		}
		r.excludes[pathKey(filepath.ToSlash(name))] = true
	}
	r.git, err = gitops.Executable()
	if err != nil {
		return nil, err
	}
	r.ref = ref
	if !strings.HasPrefix(ref, "refs/") {
		return nil, fmt.Errorf("expected a full Git ref: %q", ref)
	}
	if rel, err := filepath.Rel(r.work, r.dir); err == nil && filepath.IsLocal(rel) && !r.Excluded(filepath.ToSlash(rel)) {
		return nil, errors.New("snapshot store inside work directory must be excluded")
	}
	if err := r.initStore(ctx); err != nil {
		return nil, err
	}
	if _, err := r.output(ctx, "check-ref-format", ref); err != nil {
		return nil, err
	}
	return r, nil
}

func resolveRepo(workDir, gitDir string) (*Repo, error) {
	work, err := gitops.PhysicalPath(workDir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(work)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, lang.Errorf("work directory is not a directory: %s", work)
	}
	dir, err := filepath.Abs(gitDir)
	if err != nil {
		return nil, err
	}
	dir, err = resolveDestination(dir)
	if err != nil {
		return nil, err
	}
	if rel, err := filepath.Rel(pathKey(dir), pathKey(work)); err == nil && filepath.IsLocal(rel) {
		return nil, errors.New("a snapshot work directory cannot be inside its store")
	}
	known := &storeMemo{trees: map[string]map[string]entry{}, diffs: map[[2]string][]Change{}}
	return &Repo{mu: new(sync.Mutex), work: work, dir: dir, excludes: make(map[string]bool), known: known}, nil
}

func (r *Repo) initStore(ctx context.Context) error {
	r.setEnv(gitops.EmptyTree(""))
	marker := filepath.Join(r.dir, "snapshot-empty-config")
	info, err := os.Lstat(marker)
	if errors.Is(err, os.ErrNotExist) {
		if err := r.publishStore(ctx); err != nil {
			return err
		}
		info, err = os.Lstat(marker)
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != 0 {
		return errors.New("invalid snapshot store configuration")
	}
	return nil
}

func (r *Repo) publishStore(ctx context.Context) (err error) {
	release, err := r.lockObjects(ctx, true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	marker := filepath.Join(r.dir, "snapshot-empty-config")
	if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// A conversation may already have file-only turn manifests in this directory.
	if err := os.MkdirAll(r.dir, 0700); err != nil {
		return err
	}
	if _, err := r.output(ctx, "init", "--bare", "--template=", "--object-format=sha1", "--initial-branch=main"); err != nil {
		return err
	}
	return fileio.WriteFile(marker, nil, 0600)
}

// setEnv takes the empty tree in the object format of the store. Git that it starts in the project's repository, which has
// the same, heeds it too.
func (r *Repo) setEnv(empty string) {
	dir := r.dir
	config := filepath.Join(dir, "snapshot-empty-config")
	// Allowlist the host environment. In particular no inherited GIT_* setting
	// (including command-line config, alternates, templates or tracing) survives.
	for _, key := range []string{"PATH", "SystemRoot", "WINDIR"} {
		if value, ok := os.LookupEnv(key); ok {
			r.env = append(r.env, key+"="+value)
		}
	}
	r.env = append(r.env, "GIT_DIR="+dir, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+config, "GIT_ATTR_NOSYSTEM=1", "LC_ALL=C",
		"GIT_ATTR_SOURCE="+empty,
		"HOME="+dir, "USERPROFILE="+dir, "XDG_CONFIG_HOME="+dir)
}

// Resolve the existing prefix before creating anything below it.
func resolveDestination(path string) (string, error) {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) && filepath.Dir(path) != path {
		parent, err := resolveDestination(filepath.Dir(path))
		return filepath.Join(parent, filepath.Base(path)), err
	}
	return gitops.PhysicalPath(path)
}

func pathKey(name string) string {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(name)
	}
	return name
}

// Project tells r that it works on a project's own folder, and names the files of the project. A repository in a folder
// that holds none of them is not the project's but a checkout of its own, in which somebody else may be at work: r leaves
// it alone as if it were excluded. A submodule is the project's.
func (r *Repo) Project(files iter.Seq[string]) { r.held = foldersOf(files) }

// Excludes names what r leaves alone, with the repositories that it found.
func (r *Repo) Excludes() []string { return slices.Sorted(maps.Keys(r.excludes)) }

// foldersOf gives files, submodules among them, and the folders they are in.
func foldersOf(files iter.Seq[string]) map[string]bool {
	held := map[string]bool{}
	for p := range files {
		for p != "" && p != "." && !held[pathKey(p)] {
			held[pathKey(p)] = true
			p = path.Dir(p)
		}
	}
	return held
}

// apart tells that a folder with these entries is a repository of its own, by what the project holds.
func apart(dir string, entries []fs.DirEntry, held map[string]bool) bool {
	return dir != "." && !held[pathKey(dir)] && slices.ContainsFunc(entries, func(d fs.DirEntry) bool { return strings.EqualFold(d.Name(), ".git") })
}

// Covers reports whether a snapshot taken with these exclusions speaks for the
// slash-separated project path name: it records every file outside the excluded
// folders and .git, so a file it lacks there did not exist.
func Covers(excludes []string, name string) bool {
	if !filepath.IsLocal(filepath.FromSlash(name)) {
		return false
	}
	r := Repo{excludes: map[string]bool{}}
	for _, ex := range excludes {
		r.excludes[pathKey(filepath.ToSlash(filepath.Clean(ex)))] = true
	}
	return !r.Excluded(name)
}

// Excluded reports whether a slash-separated worktree path is protected.
func (r *Repo) Excluded(name string) bool { return r.outside(name) != "" }

// outside gives what r leaves alone and a path lies in, empty for nothing.
func (r *Repo) outside(name string) string {
	var prefix string
	for part := range strings.SplitSeq(name, "/") {
		prefix = path.Join(prefix, part)
		if strings.EqualFold(part, ".git") || r.excludes[pathKey(prefix)] {
			return prefix
		}
	}
	return ""
}

// inTheWay says that something which r leaves alone lies where a file is to go.
func inTheWay(name, there string) error {
	return lang.Errorf("%s: 이 자리에 `%s`이(가) 이미 있어 쓰지 않았습니다. Git이 무시하는 것이거나 다른 저장소, 또는 이름의 대소문자만 다른 파일입니다. 그것을 옮기거나 지운 뒤 다시 하세요. 이 파일이 필요 없으면 커밋에서 빼도 됩니다", name, there)
}

// command runs Git on what r keeps. Names there are apart that differ only in case, whatever the disk under them can hold: Git
// would otherwise write a file down under the name that it had before.
func (r *Repo) command(ctx context.Context, args ...string) *exec.Cmd {
	return r.isolated(ctx, append([]string{"-c", "core.ignorecase=false"}, args...)...)
}

// baseCommand runs Git on the pinned base checkout, whose names and ignore rules mean what they do on this disk.
func (r *Repo) baseCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := r.isolated(ctx, append([]string{"--git-dir=" + filepath.Join(r.ignoreDir, ".git"), "--work-tree=" + r.ignoreDir}, args...)...)
	cmd.Dir = r.ignoreDir
	return cmd
}

func (r *Repo) isolated(ctx context.Context, args ...string) *exec.Cmd {
	empty := filepath.Join(r.dir, "snapshot-empty-config")
	cmd := gitops.Command(ctx, r.git, append([]string{
		"-c", "core.hooksPath=" + empty, "-c", "core.attributesFile=" + empty,
		"-c", "core.fsmonitor=false", "-c", "gc.auto=0", "-c", gitops.LongPaths,
	}, args...)...)
	cmd.Dir, cmd.Env = r.dir, r.env
	return cmd
}

func (r *Repo) run(ctx context.Context, out io.Writer, args ...string) error {
	cmd := r.command(ctx, args...)
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = out, &stderr
	if err := cmd.Run(); err != nil {
		return gitops.CommandError(args, err, stderr.Bytes())
	}
	return nil
}

func (r *Repo) output(ctx context.Context, args ...string) ([]byte, error) {
	var out bytes.Buffer
	err := r.run(ctx, &out, args...)
	return out.Bytes(), err
}

func checkID(id string) error {
	if len(id) == 40 {
		if _, err := hex.DecodeString(id); err == nil {
			return nil
		}
	}
	return errors.New("expected a full snapshot ID")
}

type entry struct{ mode, oid string }

// TreeIDs identify snapshots' contents independently of their history, in one Git call.
func (r *Repo) TreeIDs(ctx context.Context, ids ...string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := []string{"rev-parse"}
	for _, id := range ids {
		if err := checkID(id); err != nil {
			return nil, err
		}
		args = append(args, id+"^{tree}")
	}
	out, err := r.output(ctx, args...)
	if err != nil {
		return nil, err
	}
	trees := strings.Fields(string(out))
	if len(trees) != len(ids) {
		return nil, fmt.Errorf("git rev-parse: %d trees for %d snapshots", len(trees), len(ids))
	}
	return trees, nil
}

func (r *Repo) tree(ctx context.Context, id string) (map[string]entry, error) {
	if files, ok := r.known.tree(id); ok {
		return files, nil
	}
	files, err := r.listTree(ctx, id)
	if err == nil {
		r.known.keepTree(id, files)
	}
	return files, err
}

func (r *Repo) listTree(ctx context.Context, id string) (map[string]entry, error) {
	files := make(map[string]entry)
	if err := checkID(id); err != nil {
		return nil, err
	}
	out, err := r.output(ctx, "ls-tree", "-rz", id+"^{commit}")
	if err != nil {
		return nil, err
	}
	for row := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if row == "" {
			continue
		}
		header, name, ok := strings.Cut(row, "\t")
		h := strings.Fields(header)
		local := filepath.FromSlash(name)
		if !ok || len(h) != 3 || h[1] != "blob" || !filepath.IsLocal(local) || local == "." || filepath.ToSlash(filepath.Clean(local)) != name {
			return nil, fmt.Errorf("invalid snapshot entry %q", row)
		}
		files[name] = entry{h[0], h[2]}
	}
	return files, nil
}
