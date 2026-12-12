package snapshot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
)

// Turn identifies the worktree and Git metadata saved before its first sandbox call.
type Turn struct {
	Tree, Head, Branch, Work, GitDir, CommonDir, Format string
	Excludes                                            []string
}

// CaptureTurn saves all refs, including refs outside heads and tags. A detached
// HEAD can be unreachable from those refs, so fetch it explicitly too.
func (r *Repo) CaptureTurn(ctx context.Context, seq int) (Turn, error) {
	t := Turn{Work: r.work}
	out, err := readWorktreeGit(ctx, r.work, nil, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir", "--show-object-format")
	if err != nil {
		return t, err
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 3 {
		return t, errors.New("Git 작업 폴더 형식 오류")
	}
	t.GitDir, t.CommonDir, t.Format = lines[0], lines[1], lines[2]
	head, err := os.ReadFile(filepath.Join(t.GitDir, "HEAD"))
	if err != nil {
		return t, err
	}
	ref := strings.TrimSpace(string(head))
	if target, ok := strings.CutPrefix(ref, "ref: "); ok {
		t.Branch = target
	}
	store, err := r.refStore(ctx, t.Format)
	if err != nil {
		return t, err
	}
	prefix := strconv.Itoa(seq)
	args := []string{"fetch", "--quiet", r.uploadPack(), "--atomic", "--no-tags", "--prune", "--no-recurse-submodules", "--no-write-fetch-head", "--", r.work, "+refs/*:refs/turns/" + prefix + "/*"}
	out, err = readWorktreeGit(ctx, r.work, nil, "rev-parse", "--verify", "--quiet", "HEAD")
	if err == nil {
		t.Head = strings.TrimSpace(string(out))
		args = append(args, "+HEAD:refs/turn-heads/"+prefix)
	} else if t.Branch == "" || !isMissingRef(err) {
		return t, err
	}
	if _, err = store.output(ctx, args...); err != nil {
		return t, err
	}
	t.Tree, err = r.Snapshot(ctx)
	return t, err
}

// uploadPack is the fetch option for a local source. Its upload-pack runs as
// a separate process without our -c settings, and without long paths it
// cannot read long refs. It also shows refs that the source's configuration
// hides from fetches: a backup without them would let a restore prune them.
func (r *Repo) uploadPack() string {
	return "--upload-pack='" + strings.ReplaceAll(r.git, "'", `'\''`) + "' -c " + gitops.LongPaths +
		" -c uploadpack.hideRefs=!refs -c transfer.hideRefs=!refs upload-pack"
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
		return nil, fmt.Errorf("알 수 없는 Git 객체 형식: %s", format)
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

// DropTurn deletes the refs a failed CaptureTurn may have written for seq, so
// a turn that cannot be restored keeps no partial backup.
func (r *Repo) DropTurn(ctx context.Context, seq int) error {
	prefix := strconv.Itoa(seq)
	stores := []*Repo{r}
	if _, err := os.Lstat(filepath.Join(r.dir, "project.git")); err == nil {
		stores = append(stores, r.projectStore())
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var errs []error
	r.mu.Lock()
	defer r.mu.Unlock()
	r.known.setTip("", false)
	for _, s := range stores {
		refs, err := s.output(ctx, "for-each-ref", "--format=delete %(refname)", "refs/turns/"+prefix+"/", "refs/turn-heads/"+prefix, r.ref)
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

func (r *Repo) RestoreTurn(ctx context.Context, seq int, t Turn) error {
	if fileio.NormalizedPath(r.work) != fileio.NormalizedPath(t.Work) {
		return fmt.Errorf("작업 폴더의 실제 경로가 바뀜: %s", r.work)
	}
	if err := checkID(t.Tree); err != nil {
		return err
	}
	if err := r.restoreGitDir(ctx, t); err != nil {
		return err
	}
	if err := r.checkTrusted(ctx, t); err != nil {
		return err
	}
	store, err := r.refStore(ctx, t.Format)
	if err != nil {
		return err
	}
	prefix := strconv.Itoa(seq)
	args := []string{"fetch", "--quiet", r.uploadPack(), "--atomic", "--prune", "--update-head-ok", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head", "--", store.dir, "+refs/turns/" + prefix + "/*:refs/*"}
	if t.Head != "" {
		args = append(args, "refs/turn-heads/"+prefix)
	}
	if err := r.projectGit(ctx, t, args...); err != nil {
		return err
	}
	if t.Branch != "" {
		err = r.projectGit(ctx, t, "symbolic-ref", "HEAD", t.Branch)
	} else {
		err = r.projectGit(ctx, t, "update-ref", "--no-deref", "HEAD", t.Head)
	}
	if err != nil {
		return fmt.Errorf("브랜치와 ref는 되돌렸고 HEAD·인덱스·파일은 되돌리지 못함: %w", err)
	}
	if err := r.restoreIndex(ctx, t); err != nil {
		return fmt.Errorf("브랜치·ref·HEAD는 되돌렸고 인덱스·파일은 되돌리지 못함: %w", err)
	}
	if err := r.Restore(ctx, t.Tree); err != nil {
		return fmt.Errorf("브랜치·ref·HEAD·인덱스는 되돌렸고 파일은 다 되돌리지 못함: %w", err)
	}
	return nil
}

// checkTrusted asks the person's Git whether it still trusts the checkout. The
// recorded Git folder is named explicitly later, which skips Git's ownership check.
func (r *Repo) checkTrusted(ctx context.Context, t Turn) error {
	out, err := readWorktreeGit(ctx, r.work, nil, "rev-parse", "--path-format=absolute", "--git-dir")
	if err != nil {
		return err
	}
	if fileio.NormalizedPath(strings.TrimSpace(string(out))) != fileio.NormalizedPath(t.GitDir) {
		return fmt.Errorf("Git 폴더가 바뀜: %s", strings.TrimSpace(string(out)))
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

func (r *Repo) restoreGitDir(ctx context.Context, t Turn) error {
	dot := filepath.Join(r.work, ".git")
	linked := fileio.NormalizedPath(t.GitDir) != fileio.NormalizedPath(dot)
	info, err := os.Lstat(dot)
	if err == nil {
		if info.IsDir() == linked || !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("Git 폴더가 바뀜: %s", dot)
		}
		if linked {
			pointer, err := os.ReadFile(dot)
			if err != nil {
				return err
			}
			dest, ok := strings.CutPrefix(strings.TrimSpace(string(pointer)), "gitdir: ")
			if !filepath.IsAbs(dest) {
				dest = filepath.Join(r.work, dest)
			}
			if !ok || fileio.NormalizedPath(dest) != fileio.NormalizedPath(t.GitDir) {
				return fmt.Errorf("Git 연결이 바뀜: %s", dot)
			}
		}
		return r.repairGitDir(ctx, t)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if linked {
		if _, err := os.Stat(t.GitDir); err != nil {
			return err
		}
		if err := r.repairGitDir(ctx, t); err != nil {
			return err
		}
		return fileio.WriteFile(dot, []byte("gitdir: "+filepath.ToSlash(t.GitDir)+"\n"), 0600)
	}
	return r.repairGitDir(ctx, t)
}
