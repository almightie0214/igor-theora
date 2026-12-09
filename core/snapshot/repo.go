// Package snapshot records an implementer's files in a separate, harness-owned
// bare Git repository. A Repo serializes Snapshot and Restore.
package snapshot

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/fileio"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/gitops"
)

type Repo struct {
	mu                  *sync.Mutex // Copies used for temporary Git environments share this lock.
	work, dir, git, ref string
	env                 []string
	ignoreDir           string
	local               map[string]bool
	ignores             *baseIgnores // nil until SetExportBase
	excludes            map[string]bool
	memo                *runMemo
}

// runMemo keeps one run's snapshot listings. Snapshot ids are immutable and
// the export base stays put for the run, so each listing is computed once.
type runMemo struct {
	mu    sync.Mutex
	lists map[string]map[string]entry
}

// ForRun returns a copy that lists each snapshot at most once. Use it for one
// gate or catch-up run only: ignore rules may change between runs.
func (r *Repo) ForRun() *Repo {
	c := *r
	c.memo = &runMemo{lists: map[string]map[string]entry{}}
	return &c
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
			return nil, fmt.Errorf("invalid exclusion %q", name)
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
		return nil, fmt.Errorf("work directory is not a directory: %s", work)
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
	return &Repo{mu: new(sync.Mutex), work: work, dir: dir, excludes: make(map[string]bool)}, nil
}

func (r *Repo) initStore(ctx context.Context) error {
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
	r.setEnv()
	return nil
}

func (r *Repo) publishStore(ctx context.Context) (err error) {
	release, err := r.HoldObjects(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	parent := filepath.Dir(r.dir)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".snapshot-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(tmp)) }()
	staged := *r
	staged.dir = tmp
	staged.setEnv()
	if err := os.WriteFile(filepath.Join(tmp, "snapshot-empty-config"), nil, 0600); err != nil {
		return err
	}
	if _, err := staged.output(ctx, "init", "--bare", "--template=", "--object-format=sha1", "--initial-branch=main"); err != nil {
		return err
	}
	// Windows cannot replace even an empty directory with a directory rename.
	if entries, err := os.ReadDir(r.dir); err == nil && len(entries) == 0 {
		// Remove only an empty directory. If another publisher won,
		// the rename below finds its nonempty store and validates it.
		if err := os.Remove(r.dir); err != nil && !errors.Is(err, os.ErrNotExist) {
			if _, ready := os.Lstat(filepath.Join(r.dir, "snapshot-empty-config")); ready != nil {
				return err
			}
		}
	}
	if err := os.Rename(tmp, r.dir); err != nil {
		// Another initializer may already have published its complete store.
		if _, existing := os.Lstat(filepath.Join(r.dir, "snapshot-empty-config")); existing != nil {
			return err
		}
	}
	return nil
}

func (r *Repo) setEnv() {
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
		"GIT_ATTR_SOURCE=4b825dc642cb6eb9a060e54bf8d69288fbee4904", // empty SHA-1 tree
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

// Excluded reports whether a slash-separated worktree path is protected.
func (r *Repo) Excluded(name string) bool {
	name = pathKey(name)
	var prefix string
	for part := range strings.SplitSeq(name, "/") {
		prefix += part
		if strings.EqualFold(part, ".git") || r.excludes[prefix] {
			return true
		}
		prefix += "/"
	}
	return false
}

func (r *Repo) command(ctx context.Context, args ...string) *exec.Cmd {
	empty := filepath.Join(r.dir, "snapshot-empty-config")
	cmd := exec.CommandContext(ctx, r.git, append([]string{
		"-c", "core.hooksPath=" + empty, "-c", "core.attributesFile=" + empty,
		"-c", "core.fsmonitor=false", "-c", "gc.auto=0",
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

// TreeID identifies a snapshot's contents independently of its history.
func (r *Repo) TreeID(ctx context.Context, id string) (string, error) {
	if err := checkID(id); err != nil {
		return "", err
	}
	out, err := r.output(ctx, "rev-parse", "--verify", id+"^{tree}")
	return strings.TrimSpace(string(out)), err
}

// FileHashes returns a blob ID for each requested path, or an empty string for an absent file.
func (r *Repo) FileHashes(ctx context.Context, id string, paths []string) (map[string]string, error) {
	files, err := r.tree(ctx, id)
	if err != nil {
		return nil, err
	}
	hashes := make(map[string]string, len(paths))
	for _, name := range paths {
		hashes[name] = files[name].oid
	}
	return hashes, nil
}

func (r *Repo) tree(ctx context.Context, id string) (map[string]entry, error) {
	return r.memo.load("tree "+id, func() (map[string]entry, error) { return r.listTree(ctx, id) })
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
