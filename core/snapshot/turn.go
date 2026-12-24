package snapshot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Turn identifies the worktree and Git metadata saved before its first sandbox call.
type Turn struct {
	Tree, Head, Branch, Work, GitDir, CommonDir, Format string
	Excludes                                            []string
}

// CaptureTurn saves all refs under a name, including refs outside heads and tags. A detached
// HEAD can be unreachable from those refs, so fetch it explicitly too.
func (r *Repo) CaptureTurn(ctx context.Context, name string) (Turn, error) {
	t := Turn{Work: r.work}
	out, err := readWorktreeGit(ctx, r.work, nil, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir", "--show-object-format", "--verify", "--quiet", "HEAD")
	// With an unborn branch Git still prints all three repository fields.
	if err != nil && !isMissingRef(err) {
		return t, err
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if err == nil && len(lines) == 4 {
		t.Head = lines[3]
	} else if err == nil || len(lines) != 3 {
		return t, lang.Errorf("Git 작업 폴더 형식 오류")
	}
	t.GitDir, t.CommonDir, t.Format = lines[0], lines[1], lines[2]
	branch, readErr := headBranch(t.GitDir)
	if readErr != nil {
		return t, readErr
	}
	if t.Branch = branch; branch == "" && err != nil {
		return t, err
	}
	store, err := r.refStore(ctx, t.Format)
	if err != nil {
		return t, err
	}
	args := []string{"fetch", "--quiet", r.uploadPack(), "--atomic", "--no-tags", "--prune", "--no-recurse-submodules", "--no-write-fetch-head", "--", r.work, "+refs/*:refs/turns/" + name + "/*"}
	if t.Head != "" {
		args = append(args, "+HEAD:refs/turn-heads/"+name)
	}
	if _, err = store.output(ctx, args...); err != nil {
		return t, err
	}
	t.Tree, err = r.Snapshot(ctx)
	t.Excludes = r.Excludes()
	return t, err
}

// CaptureFiles saves the files alone, of a folder that has no repository now.
func (r *Repo) CaptureFiles(ctx context.Context) (t Turn, err error) {
	t.Work = r.work
	t.Tree, err = r.Snapshot(ctx)
	t.Excludes = r.Excludes()
	return t, err
}

// headBranch names the branch a checkout is on, none when its HEAD is detached.
func headBranch(gitDir string) (string, error) {
	head, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	branch, ok := strings.CutPrefix(strings.TrimSpace(string(head)), "ref: ")
	if !ok {
		branch = ""
	}
	return branch, err
}

// uploadPack also shows refs that the source's configuration hides from
// fetches: a backup without them would let a restore prune them.
func (r *Repo) uploadPack() string {
	return gitops.UploadPack(r.git, "uploadpack.hideRefs=!refs", "transfer.hideRefs=!refs")
}

func isMissingRef(err error) bool {
	exit, ok := errors.AsType[*exec.ExitError](err)
	return ok && exit.ExitCode() == 1
}

// The worktree snapshot store uses SHA-1. A SHA-256 checkout keeps its refs
// in a repository with the matching object format inside the private store.
func (r *Repo) refStore(ctx context.Context, format string) (*Repo, error) {
	if format == "sha1" {
		return r, nil
	}
	if format != "sha256" {
		return nil, lang.Errorf("알 수 없는 Git 객체 형식: %s", format)
	}
	sub := r.projectStore()
	if err := os.MkdirAll(sub.dir, 0700); err != nil {
		return nil, err
	}
	_, err := sub.output(ctx, "init", "--bare", "--template=", "--object-format=sha256", "--initial-branch=main")
	return sub, err
}

func (r *Repo) projectStore() *Repo {
	sub := *r
	sub.dir = filepath.Join(r.dir, "project.git")
	sub.env = nil
	sub.known = nil // another store: its ref and listings are its own
	sub.setEnv()
	return &sub
}

// DropTurn deletes the refs that a store keeps under a name, also those a failed CaptureTurn may have written, so that a turn
// that cannot be restored keeps no partial backup.
func DropTurn(ctx context.Context, dir, name string) error {
	r, err := comparisonRepo(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	stores := []*Repo{r}
	if _, err := os.Lstat(filepath.Join(r.dir, "project.git")); err == nil {
		stores = append(stores, r.projectStore())
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var errs []error
	for _, s := range stores {
		refs, err := s.output(ctx, "for-each-ref", "--format=delete %(refname)", "refs/turns/"+name+"/", "refs/turn-heads/"+name, "refs/snapshots/"+name)
		if err == nil && len(refs) > 0 {
			args := []string{"update-ref", "--stdin"}
			cmd := s.command(ctx, args...)
			cmd.Stdin = bytes.NewReader(refs)
			if out, runErr := cmd.CombinedOutput(); runErr != nil {
				err = gitops.CommandError(args, runErr, out)
			}
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s.dir, err))
		}
	}
	return errors.Join(errs...)
}

// RestoreTurn puts the files, HEAD and refs back as they were. Of the refs it leaves those that spared names.
func (r *Repo) RestoreTurn(ctx context.Context, name string, t Turn) error {
	if fileio.NormalizedPath(r.work) != fileio.NormalizedPath(t.Work) {
		return lang.Errorf("작업 폴더의 실제 경로가 바뀜: %s", r.work)
	}
	saved, err := r.tree(ctx, t.Tree)
	if err != nil {
		return err
	}
	r.Project(maps.Keys(saved))
	if t.GitDir == "" {
		return r.Restore(ctx, t.Tree)
	}
	remade, err := r.restoreGitDir(ctx, t)
	if err != nil {
		return err
	}
	if err := r.checkTrusted(ctx, t); err != nil {
		return err
	}
	store, err := r.refStore(ctx, t.Format)
	if err != nil {
		return err
	}
	if err := r.restoreRefs(ctx, store, name, t, remade); err != nil {
		return err
	}
	if t.Branch != "" {
		err = r.projectGit(ctx, t, "symbolic-ref", "HEAD", t.Branch)
	} else {
		err = r.projectGit(ctx, t, "update-ref", "--no-deref", "HEAD", t.Head)
	}
	if err != nil {
		return lang.Errorf("브랜치와 ref는 되돌렸고 HEAD·인덱스·파일은 되돌리지 못함: %w", err)
	}
	if err := r.restoreIndex(ctx, t); err != nil {
		return lang.Errorf("브랜치·ref·HEAD는 되돌렸고 인덱스·파일은 되돌리지 못함: %w", err)
	}
	if err := r.Restore(ctx, t.Tree); err != nil {
		return lang.Errorf("브랜치·ref·HEAD·인덱스는 되돌렸고 파일은 다 되돌리지 못함: %w", err)
	}
	return nil
}

// restoreRefs takes the refs from the backup, all but the spared. Of a repository that was made anew all come back, and what
// is left of one that broke stays.
func (r *Repo) restoreRefs(ctx context.Context, store *Repo, name string, t Turn, remade bool) error {
	args := []string{"fetch", "--quiet", r.uploadPack(), "--atomic", "--update-head-ok", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head"}
	var spared []string
	if !remade {
		var err error
		if spared, err = r.spared(ctx, store, name, t); err != nil {
			return err
		}
		args = append(args, "--prune")
	}
	args = append(args, "--", store.dir, "+refs/turns/"+name+"/*:refs/*")
	for _, ref := range spared {
		args = append(args, "^refs/turns/"+name+"/"+ref)
	}
	if t.Head != "" {
		args = append(args, "refs/turn-heads/"+name)
	}
	return r.projectGit(ctx, t, args...)
}

// spared names, without their refs/, the refs that belong to more than this checkout, so that a restore neither moves nor
// deletes them: what the person put aside with git stash, whose list is in no ref and would be lost; what the remotes
// have; the branches that other checkouts are on; and those of Theora's own checkouts. The branch that this one is on, and
// the one it goes back to, are its own.
func (r *Repo) spared(ctx context.Context, store *Repo, backup string, t Turn) ([]string, error) {
	on, err := headBranch(t.GitDir)
	if err != nil {
		return nil, err
	}
	list, err := readWorktreeGit(ctx, r.work, nil, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	names := []string{"stash", "remotes/*"}
	folder, own := "", false
	for line := range strings.Lines(string(list)) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch {
		case key == "worktree":
			folder = value
		case key != "branch":
		case value == on && !own:
			own = true
		case value == t.Branch:
			return nil, lang.Errorf("돌아갈 브랜치 %s을 다른 작업 폴더가 쓰고 있어 되돌리지 않았습니다: %s", strings.TrimPrefix(value, "refs/heads/"), folder)
		default:
			names = append(names, strings.TrimPrefix(value, "refs/"))
		}
	}
	here, err := readWorktreeGit(ctx, r.work, nil, "for-each-ref", "--format=%(refname:lstrip=1)", "refs/heads/theora/")
	if err != nil {
		return nil, err
	}
	saved, err := store.output(ctx, "for-each-ref", "--format=%(refname:lstrip=3)", "refs/turns/"+backup+"/heads/theora/")
	for name := range strings.FieldsSeq(string(here) + "\n" + string(saved)) {
		if ref := "refs/" + name; ref != on && ref != t.Branch && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names, err
}

// checkTrusted asks the person's Git whether it still trusts the checkout. The
// recorded Git folder is named explicitly later, which skips Git's ownership check.
func (r *Repo) checkTrusted(ctx context.Context, t Turn) error {
	out, err := readWorktreeGit(ctx, r.work, nil, "rev-parse", "--path-format=absolute", "--git-dir")
	if err != nil {
		return err
	}
	if fileio.NormalizedPath(strings.TrimSpace(string(out))) != fileio.NormalizedPath(t.GitDir) {
		return lang.Errorf("Git 폴더가 바뀜: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// restoreIndex initializes the index a deleted .git lost, without touching working files.
func (r *Repo) restoreIndex(ctx context.Context, t Turn) error {
	if t.Head == "" {
		return nil
	}
	_, err := os.Stat(filepath.Join(t.GitDir, "index"))
	if errors.Is(err, os.ErrNotExist) {
		return r.projectGit(ctx, t, "read-tree", t.Head)
	}
	return err
}

// projectGit writes the project's saved Git metadata as the person's own Git
// would, with their configuration and hooks. The recorded directories are named
// explicitly because restore may run after the checkout lost its .git.
func (r *Repo) projectGit(ctx context.Context, t Turn, args ...string) error {
	cmd, err := gitops.ProjectCommand(ctx, r.work, append([]string{"-c", "maintenance.auto=false", "-c", "fetch.writeCommitGraph=false", "-c", "core.logAllRefUpdates=false", "--no-replace-objects"}, args...)...)
	if err != nil {
		return err
	}
	cmd.Env = append(cmd.Env, "GIT_DIR="+t.GitDir, "GIT_COMMON_DIR="+t.CommonDir, "GIT_WORK_TREE="+r.work)
	if out, err := cmd.CombinedOutput(); err != nil {
		return gitops.CommandError(args, err, out)
	}
	return nil
}

// restoreGitDir tells whether it made the repository anew.
func (r *Repo) restoreGitDir(ctx context.Context, t Turn) (remade bool, err error) {
	dot := filepath.Join(r.work, ".git")
	linked := fileio.NormalizedPath(t.GitDir) != fileio.NormalizedPath(dot)
	info, err := os.Lstat(dot)
	if err == nil {
		if info.IsDir() == linked || !info.IsDir() && !info.Mode().IsRegular() {
			return false, lang.Errorf("Git 폴더가 바뀜: %s", dot)
		}
		if linked {
			pointer, err := os.ReadFile(dot)
			if err != nil {
				return false, err
			}
			dest, ok := strings.CutPrefix(strings.TrimSpace(string(pointer)), "gitdir: ")
			if !filepath.IsAbs(dest) {
				dest = filepath.Join(r.work, dest)
			}
			if !ok || fileio.NormalizedPath(dest) != fileio.NormalizedPath(t.GitDir) {
				return false, lang.Errorf("Git 연결이 바뀜: %s", dot)
			}
		}
		return r.repairGitDir(ctx, t)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if linked {
		if _, err := os.Stat(t.GitDir); err != nil {
			return false, err
		}
		if _, err := r.repairGitDir(ctx, t); err != nil {
			return false, err
		}
		return false, fileio.WriteFile(dot, []byte("gitdir: "+filepath.ToSlash(t.GitDir)+"\n"), 0600)
	}
	return r.repairGitDir(ctx, t)
}
