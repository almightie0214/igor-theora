package taskloop

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

func (r *run) actualFolder(ctx context.Context) (string, error) {
	checkouts, err := gitops.Checkouts(ctx, r.task.Repo)
	for _, c := range checkouts {
		if c.Branch == "refs/heads/"+r.task.Base {
			return c.Folder, err
		}
	}
	return "", err
}

func (r *run) updateLocal(ctx context.Context, old string) (string, error) {
	dir, err := r.actualFolder(ctx)
	if err != nil {
		return "", err
	}
	ok, err := userAncestor(ctx, r.task.Repo, old, r.landing.Commit)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", lang.Errorf("로컬 base가 착륙 도중 변경됨")
	}
	if dir == "" {
		if err = r.localAllowed(); err != nil {
			return "", err
		}
		_, err := userGit(ctx, r.task.Repo, nil, nil, "update-ref", "refs/heads/"+r.task.Base, r.landing.Commit, old)
		return "base ref 갱신", err
	}
	f := r.folder(dir)
	return f.update(ctx, old, r.landing.Commit, func(work string, b folderBackup) (mergedFolder, error) {
		return r.mergeUserChanges(ctx, f, old, work, b)
	})
}

func (r *run) folder(dir string) localFolder {
	return localFolder{git: r.git, dir: dir, branch: "refs/heads/" + r.task.Base, objects: r.exportDir(), store: r.storeDir(), ref: r.ref, scratch: r.dir, allowed: r.localAllowed, progress: r.opts.Progress}
}

func (r *run) mergeUserChanges(ctx context.Context, f localFolder, old, work string, b folderBackup) (m mergedFolder, err error) {
	landed, err := userValue(ctx, f.dir, "rev-parse", r.landing.Commit+"^{tree}")
	if err != nil || !b.dirty {
		return mergedFolder{files: r.landing.Commit, index: landed, action: "갱신"}, err
	}
	r.landing.Backup = b.id
	if err := r.saveLanding(); err != nil {
		return m, err
	}
	files, conflicts, err := f.overlay(ctx, old, r.landing.Commit, work)
	if err != nil {
		return m, err
	}
	m.action = "미커밋 작업과 스테이징 복원"
	index, kept, err := f.mergeIndex(ctx, old, r.landing.Commit, b)
	if err != nil {
		return m, err
	}
	if !kept {
		m.action = "미커밋 작업 복원, 충돌한 스테이징은 백업 " + b.id + "에서 복구 가능"
	}
	m.files, m.index = files, index
	if len(conflicts) > 0 {
		m.files, err = r.resolveWorktree(ctx, f, files, conflicts)
	}
	return m, err
}

// localFolder is a folder where a person works. An update changes nothing in there that is not as it was read.
type localFolder struct {
	git      localGit
	dir      string
	branch   string                  // the full name of the one that it has to be on
	objects  string                  // a repository of Theora's with the commits, which takes the trees that are made on the way
	store    string                  // the snapshot repository that keeps what was in the folder
	ref      string                  // what the names of its refs in there begin with
	scratch  string                  // for temporary files and the journal
	allowed  func() error            // asked before anything is changed
	progress io.Writer               // hears of a hook that failed
	settle   func(localUpdate) error // writes down what came of an update once the folder holds it, nil for nothing
}

type folderBackup struct {
	repo           *snapshot.Repo
	raw, index, id string
	tree           string // of raw
	excludes       []string
	dirty          bool // It holds something that is not committed.
}

// mergedFolder is what a folder is to hold.
type mergedFolder struct{ files, index, action string }

// updateTries is how often an update begins anew because the folder changed under it.
const updateTries = 5

// update brings the folder from one commit to another. merge is given the tree of the files that are there now. It is asked
// again when they changed meanwhile, but not without end: a file may never stop to change, or not read as it was written.
func (f localFolder) update(ctx context.Context, old, commit string, merge func(work string, b folderBackup) (mergedFolder, error)) (string, error) {
	var was string
	var changed error
	for range updateTries {
		dirty, err := f.uncommitted(ctx, old)
		if err != nil {
			return "", err
		}
		var action string
		b, err := f.capture(ctx)
		if err == nil {
			if was == b.tree+b.index {
				break // Nobody changed anything since the last try, which would only be repeated.
			}
			was, b.dirty = b.tree+b.index, dirty
			action, err = f.reapply(ctx, localUpdate{Dir: f.dir, Base: old, Commit: commit, Before: b.raw, Index: b.index, Excludes: b.excludes}, b, merge)
		}
		if _, again := errors.AsType[snapshot.Changed](err); !again {
			return action, err
		}
		changed = err
	}
	return "", lang.Errorf("폴더가 읽은 대로나 쓴 대로 남아 있지 않아 그만두었습니다. 폴더는 그대로입니다 · %w", changed)
}

// uncommitted tells whether the folder, which has to be on the commit, holds more than that.
func (f localFolder) uncommitted(ctx context.Context, commit string) (bool, error) {
	actual, head, err := checkoutHead(ctx, f.dir)
	if err != nil || head != f.branch {
		return false, errors.Join(err, lang.Errorf("checkout된 base 변경됨"))
	}
	if actual != commit {
		return false, lang.Errorf("로컬 base 변경됨")
	}
	// A new submodule commit still counts; Git would run the submodule's own settings to look for dirty files.
	status, err := userGit(ctx, f.dir, nil, nil, "status", "--porcelain", "-z", "--untracked-files=normal", "--ignore-submodules=dirty")
	return len(status) != 0, err
}

// capture keeps what is in the folder.
func (f localFolder) capture(ctx context.Context) (b folderBackup, err error) {
	scope, err := snapshot.ScopeOf(ctx, f.dir)
	if err != nil {
		return b, err
	}
	b.excludes = scope.Excludes
	ref := strings.TrimSuffix(f.ref, "/snapshots") + "/backup"
	b.repo, err = snapshot.Open(ctx, f.dir, f.store, ref+"-files", scope.Excludes)
	if err != nil {
		return b, err
	}
	b.repo.Project(slices.Values(scope.Tracked))
	b.raw, err = b.repo.Snapshot(ctx)
	if err != nil {
		return b, err
	}
	b.index, err = userValue(ctx, f.dir, "write-tree")
	if err != nil {
		return b, err
	}
	if err = f.git.fetch(ctx, f.objects, f.dir, b.index); err != nil {
		return b, err
	}
	index, err := f.git.commitTree(ctx, f.objects, b.index, "Theora: 인덱스 백업")
	if err != nil {
		return b, err
	}
	release, err := b.repo.HoldObjects(ctx)
	if err != nil {
		return b, err
	}
	defer func() { err = errors.Join(err, release()) }()
	if len(index) == 40 {
		// The raw folder snapshot already holds nearly every blob of the index.
		if err = f.git.copyObjects(ctx, f.store, filepath.Join(f.store, "objects"), filepath.Join(f.objects, ".git", "objects"), index, "--not", b.raw); err != nil {
			return b, err
		}
	} else {
		index, err = f.copyIndexSnapshot(ctx, index)
		if err != nil {
			return b, err
		}
	}
	tree, err := b.repo.TreeIDs(ctx, b.raw)
	if err != nil {
		return b, err
	}
	b.tree = tree[0]
	b.id, err = f.git.commitTree(ctx, f.store, b.tree, "Theora: 실제 폴더 백업", index, b.raw)
	if err != nil {
		return b, err
	}
	_, err = f.git.run(ctx, f.store, nil, "update-ref", ref+"/"+b.id, b.id)
	return b, err
}

func (f localFolder) copyIndexSnapshot(ctx context.Context, oid string) (id string, err error) {
	tmp, err := os.MkdirTemp(f.scratch, "index-copy-")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(tmp)) }()
	if err = f.git.copyBase(ctx, tmp, f.objects, oid, true); err != nil {
		return "", err
	}
	if _, err = f.git.run(ctx, tmp, nil, "checkout", "--detach", oid, "--"); err != nil {
		return "", err
	}
	s, err := snapshot.Open(ctx, tmp, f.store, f.ref+"-index", nil)
	if err != nil {
		return "", err
	}
	return s.Snapshot(ctx)
}

// A detached HEAD names itself instead of a branch.
func checkoutHead(ctx context.Context, dir string) (string, string, error) {
	out, err := userValue(ctx, dir, "rev-parse", "HEAD", "--symbolic-full-name", "HEAD")
	commit, branch, _ := strings.Cut(out, "\n")
	return commit, branch, err
}

func (f localFolder) treeInCopy(ctx context.Context, copyDir, indexFile, seed string) (string, error) {
	git := func(args ...string) ([]byte, error) { return f.copyGit(ctx, copyDir, indexFile, nil, args...) }
	if _, err := git("read-tree", seed); err != nil {
		return "", err
	}
	if _, err := git("add", "-f", "-A", "--", "."); err != nil {
		return "", err
	}
	out, err := git("write-tree")
	return strings.TrimSpace(string(out)), err
}

func (f localFolder) reapply(ctx context.Context, plan localUpdate, b folderBackup, merge func(string, folderBackup) (mergedFolder, error)) (result string, err error) {
	tmp, err := os.MkdirTemp(f.scratch, "reapply-")
	if err != nil {
		return "", err
	}
	defer func() {
		left := fileio.RemoveAll(tmp)
		if _, again := errors.AsType[snapshot.Changed](err); again && left != nil {
			err = nil // It is not to be tried again over what is left.
		}
		err = errors.Join(err, left)
	}()
	shadow := filepath.Join(tmp, "files")
	if err = os.Mkdir(shadow, 0700); err != nil {
		return "", err
	}
	if err = b.repo.Materialize(ctx, b.raw, shadow, false); err != nil {
		return "", err
	}
	work := plan.Base
	if b.dirty {
		if work, err = f.treeInCopy(ctx, shadow, filepath.Join(tmp, "build-index"), b.index); err != nil {
			return "", err
		}
	}
	merged, err := merge(work, b)
	// Recheck even when a resolver gave up: it may have been working on stale files.
	current, checkErr := b.repo.Snapshot(ctx)
	if checkErr != nil {
		return "", checkErr
	}
	if checkErr = b.repo.Same(ctx, b.raw, current); checkErr != nil {
		return "", checkErr
	}
	index, checkErr := userValue(ctx, f.dir, "write-tree")
	if checkErr != nil {
		return "", checkErr
	}
	if index != b.index {
		return "", snapshot.Changed{}
	}
	if err != nil {
		return "", err
	}
	plan.NewIndex = merged.index
	plan.After, err = f.previewCheckout(ctx, tmp, shadow, work, merged.files)
	if err != nil {
		return "", err
	}
	err = f.apply(ctx, plan, b.repo)
	if err == nil && plan.Commit != plan.Base {
		f.merged(ctx)
	}
	return merged.action, err
}

// overlay merges the tree of what is not committed on a commit into another.
func (f localFolder) overlay(ctx context.Context, old, commit, tree string) (string, []string, error) {
	oid, err := f.git.commitTree(ctx, f.objects, tree, "Theora: 미커밋 작업", old)
	if err != nil {
		return "", nil, err
	}
	return f.git.mergeTree(ctx, f.objects, old, commit, oid)
}

// mergeIndex tells whether what was staged can stay. The index is that of the commit otherwise.
func (f localFolder) mergeIndex(ctx context.Context, old, commit string, b folderBackup) (index string, kept bool, err error) {
	index, conflicts, err := f.overlay(ctx, old, commit, b.index)
	if err == nil && len(conflicts) > 0 {
		index, err = userValue(ctx, f.dir, "rev-parse", commit+"^{tree}")
	}
	return index, len(conflicts) == 0, err
}

// Keep temporary trees containing human changes in the private repository.
// The checkout still reads the actual repository's filter configuration.
func (f localFolder) copyEnv(index string) []string {
	return []string{"GIT_INDEX_FILE=" + index, "GIT_OBJECT_DIRECTORY=" + filepath.Join(f.objects, ".git", "objects")}
}

// copyGit runs the user's Git of the folder on a temporary work tree, index and
// Theora's objects. The file system monitor stays off: its daemon is keyed to
// the Git directory, so one started for the temporary tree would answer the
// user's own Git about the wrong folder until the tree is deleted.
func (f localFolder) copyGit(ctx context.Context, tree, index string, input []byte, args ...string) ([]byte, error) {
	return userGit(ctx, f.dir, f.copyEnv(index), input, append([]string{"-c", "core.fsmonitor=false", "--work-tree=" + tree}, args...)...)
}
