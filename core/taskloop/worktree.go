package taskloop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

func (r *run) actualFolder(ctx context.Context) (string, error) {
	out, err := userGit(ctx, r.task.Repo, nil, nil, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return "", err
	}
	for block := range strings.SplitSeq(string(out), "\x00\x00") {
		var dir string
		for line := range strings.SplitSeq(block, "\x00") {
			if value, ok := strings.CutPrefix(line, "worktree "); ok {
				dir = filepath.FromSlash(value)
			}
			if line == "branch refs/heads/"+r.task.Base {
				return dir, nil
			}
		}
	}
	return "", nil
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
	for ctx.Err() == nil {
		retry, action, err := r.syncFolder(ctx, dir, old)
		if !retry || err != nil {
			return action, err
		}
	}
	return "", ctx.Err()
}

type folderBackup struct {
	repo           *snapshot.Repo
	raw, index, id string
	excludes       []string
}

func (r *run) capture(ctx context.Context, dir string) (b folderBackup, err error) {
	tracked, err := snapshot.TrackedFiles(ctx, dir)
	if err != nil {
		return b, err
	}
	excludes, err := snapshot.OutsideFolders(ctx, dir, tracked)
	if err != nil {
		return b, err
	}
	b.excludes = excludes
	ref := strings.TrimSuffix(r.ref, "/snapshots") + "/backup"
	b.repo, err = snapshot.Open(ctx, dir, r.storeDir(), ref+"-files", excludes)
	if err != nil {
		return b, err
	}
	b.repo.Project(slices.Values(tracked))
	b.raw, err = b.repo.Snapshot(ctx)
	if err != nil {
		return b, err
	}
	b.index, err = userValue(ctx, dir, "write-tree")
	if err != nil {
		return b, err
	}
	if err = r.git.fetch(ctx, r.exportDir(), dir, b.index); err != nil {
		return b, err
	}
	index, err := r.git.commitTree(ctx, r.exportDir(), b.index, "Theora: 인덱스 백업")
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
		if err = r.git.copyObjects(ctx, r.storeDir(), filepath.Join(r.storeDir(), "objects"), filepath.Join(r.exportDir(), ".git", "objects"), index, "--not", b.raw); err != nil {
			return b, err
		}
	} else {
		index, err = r.copyIndexSnapshot(ctx, index)
		if err != nil {
			return b, err
		}
	}
	tree, err := b.repo.TreeIDs(ctx, b.raw)
	if err != nil {
		return b, err
	}
	b.id, err = r.git.commitTree(ctx, r.storeDir(), tree[0], "Theora: 실제 폴더 백업", index, b.raw)
	if err != nil {
		return b, err
	}
	_, err = r.git.run(ctx, r.storeDir(), nil, "update-ref", ref+"/"+b.id, b.id)
	return b, err
}

func (r *run) copyIndexSnapshot(ctx context.Context, oid string) (id string, err error) {
	tmp, err := os.MkdirTemp(r.dir, "index-copy-")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(tmp)) }()
	if err = r.git.copyBase(ctx, tmp, r.exportDir(), oid, true); err != nil {
		return "", err
	}
	if _, err = r.git.run(ctx, tmp, nil, "checkout", "--detach", oid, "--"); err != nil {
		return "", err
	}
	s, err := snapshot.Open(ctx, tmp, r.storeDir(), r.ref+"-index", nil)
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

func (r *run) syncFolder(ctx context.Context, dir, old string) (bool, string, error) {
	actual, head, err := checkoutHead(ctx, dir)
	if err != nil || head != "refs/heads/"+r.task.Base {
		return false, "", errors.Join(err, lang.Errorf("checkout된 base 변경됨"))
	}
	if actual != old {
		return false, "", lang.Errorf("로컬 base 변경됨")
	}
	// A new submodule commit still counts; Git would run the submodule's own settings to look for dirty files.
	status, err := userGit(ctx, dir, nil, nil, "status", "--porcelain", "-z", "--untracked-files=normal", "--ignore-submodules=dirty")
	if err != nil {
		return false, "", err
	}
	b, err := r.capture(ctx, dir)
	if err != nil {
		return false, "", err
	}
	dirty := len(status) != 0
	if dirty {
		r.landing.Backup = b.id
		if err = r.saveLanding(); err != nil {
			return false, "", err
		}
	}
	return r.reapply(ctx, dir, old, b, dirty)
}

func (r *run) treeInCopy(ctx context.Context, dir, copyDir, indexFile, seed string) (string, error) {
	git := func(args ...string) ([]byte, error) { return r.copyGit(ctx, dir, copyDir, indexFile, args...) }
	if _, err := git("read-tree", seed); err != nil {
		return "", err
	}
	if _, err := git("add", "-f", "-A", "--", "."); err != nil {
		return "", err
	}
	out, err := git("write-tree")
	return strings.TrimSpace(string(out)), err
}

func (r *run) reapply(ctx context.Context, dir, old string, b folderBackup, dirty bool) (retry bool, result string, err error) {
	tmp, err := os.MkdirTemp(r.dir, "reapply-")
	if err != nil {
		return false, "", err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(tmp)) }()
	shadow := filepath.Join(tmp, "files")
	if err = os.Mkdir(shadow, 0700); err != nil {
		return false, "", err
	}
	if err = b.repo.Materialize(ctx, b.raw, shadow, false); err != nil {
		return false, "", err
	}
	plan := localUpdate{Dir: dir, Base: old, Commit: r.landing.Commit, Before: b.raw, Index: b.index, Excludes: b.excludes}
	work := old
	target := r.landing.Commit
	action := "갱신"
	if !dirty {
		plan.NewIndex, err = userValue(ctx, dir, "rev-parse", target+"^{tree}")
		if err != nil {
			return false, "", err
		}
	} else {
		work, err = r.treeInCopy(ctx, dir, shadow, filepath.Join(tmp, "build-index"), b.index)
		if err != nil {
			return false, "", err
		}
		target, plan.NewIndex, action, err = r.mergeUserChanges(ctx, dir, old, work, b)
	}
	// Recheck even when a resolver gave up: it may have been working on stale files.
	current, checkErr := b.repo.Snapshot(ctx)
	if checkErr != nil {
		return false, "", checkErr
	}
	index, checkErr := userValue(ctx, dir, "write-tree")
	if checkErr != nil {
		return false, "", checkErr
	}
	if current != b.raw || index != b.index {
		return true, "", nil
	}
	if err != nil {
		return false, "", err
	}
	plan.After, err = r.previewCheckout(ctx, dir, tmp, shadow, work, target)
	if err != nil {
		return false, "", err
	}
	err = r.applyLocal(ctx, plan, b.repo)
	if errors.Is(err, snapshot.ErrWorktreeChanged) {
		return true, "", nil
	}
	return false, action, err
}

func (r *run) mergeUserChanges(ctx context.Context, dir, old, work string, b folderBackup) (string, string, string, error) {
	workNew, conflicts, err := r.overlayTree(ctx, old, work)
	if err != nil {
		return "", "", "", err
	}
	indexNew, indexConflicts, err := r.overlayTree(ctx, old, b.index)
	if err != nil {
		return "", "", "", err
	}
	action := "미커밋 작업과 스테이징 복원"
	if len(indexConflicts) > 0 {
		indexNew, err = userValue(ctx, dir, "rev-parse", r.landing.Commit+"^{tree}")
		if err != nil {
			return "", "", "", err
		}
		action = "미커밋 작업 복원, 충돌한 스테이징은 백업 " + b.id + "에서 복구 가능"
	}
	if len(conflicts) > 0 {
		workNew, err = r.resolveWorktree(ctx, dir, workNew, conflicts)
	}
	return workNew, indexNew, action, err
}

func (r *run) overlayTree(ctx context.Context, old, tree string) (string, []string, error) {
	oid, err := r.git.commitTree(ctx, r.exportDir(), tree, "Theora: 미커밋 작업", old)
	if err != nil {
		return "", nil, err
	}
	return r.git.mergeTree(ctx, r.exportDir(), old, r.landing.Commit, oid)
}

// Keep temporary trees containing human changes in the private repository.
// The checkout still reads the actual repository's filter configuration.
func (r *run) copyEnv(index string) []string {
	return []string{"GIT_INDEX_FILE=" + index, "GIT_OBJECT_DIRECTORY=" + filepath.Join(r.exportDir(), ".git", "objects")}
}

// copyGit runs the user's Git of dir on a temporary work tree, index and the
// export's objects. The file system monitor stays off: its daemon is keyed to
// dir's Git directory, so one started for the temporary tree would answer the
// user's own Git about the wrong folder until the tree is deleted.
func (r *run) copyGit(ctx context.Context, dir, tree, index string, args ...string) ([]byte, error) {
	return userGit(ctx, dir, r.copyEnv(index), nil, append([]string{"-c", "core.fsmonitor=false", "--work-tree=" + tree}, args...)...)
}
