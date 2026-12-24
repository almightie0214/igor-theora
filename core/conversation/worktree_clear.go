package conversation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

// ErrMerging is that a worktree stays because of a merge that is not finished: nothing can keep how far it went.
var ErrMerging = lang.Errorf("합치는 중이라 작업 사본을 치울 수 없습니다")

// Unsaved is what in a worktree only its folder or its own branch has.
type Unsaved struct {
	Files   int `json:"files"`   // that are not committed
	Commits int `json:"commits"` // that no other branch has
}

// Unsaved reads it of the folder of a conversation.
func (e *Engine) Unsaved(ctx context.Context, folder string) (u Unsaved, err error) {
	out, err := readProjectGit(ctx, folder, nil, "status", "--porcelain", "-z", "--no-renames", "--untracked-files=all", "--ignore-submodules=dirty")
	if err != nil {
		return u, err
	}
	u.Files = strings.Count(string(out), "\x00")
	on, err := readProjectGit(ctx, folder, nil, "branch", "--show-current")
	if err != nil {
		return u, err
	}
	u.Commits, err = unmerged(ctx, folder, strings.TrimSuffix(string(on), "\n"), "HEAD")
	return u, err
}

// unmerged counts the commits at the tip of a branch that no other has.
func unmerged(ctx context.Context, repo, branch, tip string) (int, error) {
	args := []string{"rev-list", "--count", tip, "--not"}
	if branch != "" {
		args = append(args, "--exclude="+branch) // By its name among the branches.
	}
	out, err := readProjectGit(ctx, repo, nil, append(args, "--branches", "--remotes")...)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(out)))
}

// MayClear tells why the worktree of a conversation has to stay for now.
func (e *Engine) MayClear(folder string) error {
	in, err := e.worksIn(folder)
	if err != nil {
		return err
	}
	for _, w := range in {
		if e.working(w.ID) {
			return lang.Errorf("일하는 중이라 치울 수 없습니다")
		}
		if slices.ContainsFunc(e.Background(w.ID), func(j Job) bool { return j.EndedAt.IsZero() }) {
			return lang.Errorf("뒤에서 도는 명령이 있어 치울 수 없습니다")
		}
	}
	return stays(folder)
}

func (e *Engine) worksIn(folder string) ([]store.HeldWorktree, error) {
	all, err := e.Store.Worktrees()
	return slices.DeleteFunc(all, func(w store.HeldWorktree) bool {
		return fileio.NormalizedPath(w.Folder) != fileio.NormalizedPath(folder)
	}), err
}

func stays(folder string) error {
	on, err := merging(folder)
	if on {
		return ErrMerging
	}
	return err
}

// merging tells whether a merge, or what is like one, was begun in a checkout and is not finished.
func merging(folder string) (bool, error) {
	link, err := permission.ReadLink(folder)
	if err != nil {
		return false, err
	}
	for _, name := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply", "BISECT_LOG"} {
		if _, err := os.Lstat(filepath.Join(link.Own, name)); err == nil {
			return true, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	return false, nil
}

// ClearWorktree removes the folder that a conversation has for itself, and keeps what is in there for when the work goes on.
func (e *Engine) ClearWorktree(ctx context.Context, id string) (err error) {
	ctx = context.WithoutCancel(ctx) // Half of it would be left if it ended with the request.
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	if c.Worktree == nil || c.Worktree.State != store.WorktreeMade {
		return lang.Errorf("치울 작업 사본이 없습니다")
	}
	if err := e.MayClear(c.Worktree.Folder); err != nil {
		return err
	}
	in, err := e.worksIn(c.Worktree.Folder)
	if err != nil {
		return err
	}
	for _, w := range in {
		goOn := e.Reserve(w.ID, false)
		if goOn == nil {
			return lang.Errorf("일하는 중이라 치울 수 없습니다")
		}
		defer func() { err = errors.Join(err, goOn()) }()
	}
	done, _, err := e.putAway(ctx, c, in)
	if err != nil {
		return err
	}
	if err := done(true); err != nil {
		return err
	}
	for _, w := range in {
		err = errors.Join(err, e.notice(w.ID, lang.Textf("작업 사본을 치웠습니다. 말을 보내면 다시 만듭니다"), nil))
	}
	return err
}

// ArchiveWorktree clears the worktree of a conversation that is to be archived, unless another works in it too: then the
// conversation takes what is in there along. The caller tells whether it was archived. files counts what only its archive
// will have.
func (e *Engine) ArchiveWorktree(ctx context.Context, id string) (done func(archived bool) error, files int, err error) {
	ctx = context.WithoutCancel(ctx)
	nothing := func(bool) error { return nil }
	c, in, err := e.withWorktree(id)
	if err != nil || len(in) == 0 {
		return nothing, 0, err
	}
	if _, err := os.Stat(c.Project); errors.Is(err, os.ErrNotExist) {
		e.Report(lang.Textf("프로젝트 폴더가 없어 작업 사본을 치우지 않고 두었습니다 (%s)", c.Worktree.Folder), nil)
		return nothing, 0, nil
	}
	alone := !slices.ContainsFunc(in, func(w store.HeldWorktree) bool { return w.ID != id && !w.Side })
	_, there := os.Stat(c.Worktree.Folder)
	switch {
	case c.Worktree.State == store.WorktreeCleared || c.Worktree.State == store.WorktreeMade && errors.Is(there, os.ErrNotExist):
		return nothing, 0, nil
	case there != nil:
		return nil, 0, there
	case c.Worktree.State == store.WorktreeNew:
		// It lets go of a name that another may take meanwhile.
		if alone {
			err = dropNewWorktree(ctx, c)
		}
		return nothing, 0, errors.Join(err, e.Store.LeaveWorktree(id))
	case !alone:
		u, err := e.Unsaved(ctx, c.Worktree.Folder)
		return nothing, u.Files, errors.Join(err, e.keepCheckout(ctx, c))
	}
	for _, w := range in {
		if w.ID != id && e.halt(w.ID) { // They go with it.
			defer func() { err = errors.Join(err, e.goOn(w.ID)) }()
		}
	}
	return e.putAway(ctx, c, in)
}

// withWorktree reads a conversation that has a worktree, and all that work in there.
func (e *Engine) withWorktree(id string) (c store.Conversation, in []store.HeldWorktree, err error) {
	all, err := e.Store.Worktrees()
	i := slices.IndexFunc(all, func(w store.HeldWorktree) bool { return w.ID == id })
	if err != nil || i < 0 {
		return c, nil, err
	}
	folder := all[i].Folder
	if in, err = e.worksIn(folder); err == nil {
		c, err = e.Store.Conversation(id)
	}
	return c, in, err
}

// putAway keeps what is in a worktree and takes its folder out of the way, which fails when another program is in there and
// then has changed nothing. done(false) puts it back, and done(true) has it removed.
func (e *Engine) putAway(ctx context.Context, c store.Conversation, in []store.HeldWorktree) (done func(bool) error, files int, err error) {
	release, err := e.holdFolder(ctx, c.Folder)
	if err != nil {
		return nil, 0, err
	}
	defer release()
	folder := c.Worktree.Folder
	if _, err := os.Lstat(filepath.Join(folder, ".git")); errors.Is(err, os.ErrNotExist) { // Something in there removed it.
		if _, err := projectGit(ctx, c.Project, nil, "worktree", "repair", folder); err != nil {
			return nil, 0, err
		}
	}
	if err := stays(folder); err != nil {
		return nil, 0, err
	}
	for _, w := range in {
		e.CloseTerminals(w.ID)
	}
	u, err := e.Unsaved(ctx, folder)
	if err != nil {
		return nil, 0, err
	}
	for _, w := range in {
		c := c
		c.ID, c.Dir = w.ID, filepath.Join(filepath.Dir(c.Dir), w.ID)
		if err := e.keepCheckout(ctx, c); err != nil {
			return nil, 0, lang.Errorf("작업 사본의 변경을 떠 두지 못해 치우지 않았습니다 (%s): %w", folder, err)
		}
	}
	w := store.ClearedWorktree{Trash: folder + ".removed", Folder: folder, Project: c.Project, Branch: c.Worktree.Branch}
	for n := 2; ; n++ {
		if _, err := os.Lstat(w.Trash); errors.Is(err, os.ErrNotExist) {
			break
		} else if err != nil {
			return nil, 0, err
		}
		w.Trash = folder + ".removed-" + strconv.Itoa(n)
	}
	e.decide(w.Trash, false)
	defer func() {
		if err != nil {
			e.decide(w.Trash, true)
		}
	}()
	if err := e.Store.AddClearedWorktree(w); err != nil {
		return nil, 0, err
	}
	if err := fileio.Rename(folder, w.Trash); err != nil {
		return nil, 0, errors.Join(lang.Errorf("다른 프로그램이 작업 사본의 폴더를 쓰고 있어 치우지 않았습니다 (%s): %w", folder, err), e.Store.DropClearedWorktree(w.Trash))
	}
	if err := e.Store.SetWorktreeState(folder, store.WorktreeCleared); err != nil {
		return nil, 0, errors.Join(err, e.moveBack(w))
	}
	e.FilesChanged(c.Folder)
	return func(gone bool) error {
		defer e.decide(w.Trash, true)
		if !gone {
			return e.moveBack(w)
		}
		e.wg.Go(func() {
			if err := e.RemoveCleared(e.ctx); err != nil && e.ctx.Err() == nil {
				e.Report(lang.Textf("치운 작업 사본을 다 지우지 못함 · 하루 안에 다시 지웁니다"), err)
			}
		})
		return nil
	}, u.Files, nil
}

// decide keeps a folder that was taken out of the way from being removed until it is decided whether it comes back.
func (e *Engine) decide(trash string, decided bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.undecided[trash] = true; decided {
		delete(e.undecided, trash)
	}
}

func (e *Engine) moveBack(w store.ClearedWorktree) error {
	if err := fileio.Rename(w.Trash, w.Folder); err != nil { // It is made again from what was kept.
		return err
	}
	return errors.Join(e.Store.SetWorktreeState(w.Folder, store.WorktreeMade), e.Store.DropClearedWorktree(w.Trash))
}

// keepCheckout keeps all of what goes with a worktree in the folder of a conversation.
func (e *Engine) keepCheckout(ctx context.Context, c store.Conversation) error {
	if err := dropBackup(ctx, c.Dir, keepName); err != nil {
		return err
	}
	return e.keepFiles(ctx, c, (*snapshot.Repo).CaptureCheckout)
}

// RemoveCleared removes the folders of cleared worktrees, what Git knows of them and the branches whose commits others have.
func (e *Engine) RemoveCleared(ctx context.Context) error {
	e.removing.Lock()
	defer e.removing.Unlock()
	list, err := e.Store.ClearedWorktrees()
	errs := []error{err}
	for _, w := range list {
		e.mu.Lock()
		wait := e.undecided[w.Trash]
		e.mu.Unlock()
		if !wait {
			errs = append(errs, e.removeCleared(ctx, w))
		}
	}
	return errors.Join(errs...)
}

func (e *Engine) removeCleared(ctx context.Context, w store.ClearedWorktree) error {
	parent := filepath.Dir(w.Folder)
	if _, err := os.Stat(parent); errors.Is(err, os.ErrNotExist) {
		if _, err := os.Stat(w.Project); errors.Is(err, os.ErrNotExist) {
			return nil // The drive may be out.
		}
	}
	if err := e.forgetCleared(context.WithoutCancel(ctx), w); err != nil {
		return err
	}
	if err := removeTree(ctx, w.Trash); err != nil {
		return lang.Errorf("치운 작업 사본의 폴더를 다 지우지 못함 (%s): %w", w.Trash, err)
	}
	return errors.Join(removeEmpty(parent), e.Store.DropClearedWorktree(w.Trash))
}

// forgetCleared has Git forget a folder, unless it was made again since.
func (e *Engine) forgetCleared(ctx context.Context, w store.ClearedWorktree) error {
	release, err := e.holdFolder(ctx, fileio.NormalizedPath(w.Folder))
	if err != nil {
		return err
	}
	defer release()
	project, err := gitops.PhysicalPath(w.Project)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := forgetGone(ctx, project, w.Folder); err != nil {
		return err
	}
	_, _, err = dropMerged(ctx, project, w.Branch)
	return err
}

// forgetGone has Git forget a worktree whose folder is not there. git worktree prune would take the person's own on a drive
// that is out now for gone.
func forgetGone(ctx context.Context, project, folder string) error {
	if _, err := os.Lstat(folder); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	known, err := knownWorktree(ctx, project, folder)
	if err != nil || !known {
		return err
	}
	_, err = projectGit(ctx, project, nil, "worktree", "remove", "--force", folder)
	return err
}

// dropMerged deletes a branch when others have all its commits and no folder is on it, and tells where it was. only counts
// the commits that just it has, which keep it.
func dropMerged(ctx context.Context, project, branch string) (was string, only int, err error) {
	ref := "refs/heads/" + branch
	tip, err := commitID(ctx, project, ref)
	if err != nil || tip == "" {
		return "", 0, err
	}
	list, err := gitops.Checkouts(ctx, project)
	if err != nil || slices.ContainsFunc(list, func(c gitops.Checkout) bool { return c.Branch == ref }) {
		return "", 0, err
	}
	if only, err = unmerged(ctx, project, branch, tip); err != nil || only > 0 {
		return "", only, err
	}
	// Of two branches on the same commits one stays.
	_, err = projectGit(ctx, project, nil, "update-ref", "-d", ref, tip)
	return tip, 0, err
}

// DeleteBranch deletes one that has no commits of its own, and tells where it was.
func (e *Engine) DeleteBranch(ctx context.Context, repo, name string) (was string, err error) {
	index, err := openIndex(repo)
	if err != nil {
		return "", err
	}
	ctx = context.WithoutCancel(ctx)
	e.projects.Lock()
	defer e.projects.Unlock()
	was, only, err := dropMerged(ctx, index.top, name)
	switch {
	case err != nil:
		return "", err
	case only > 0:
		return "", lang.Errorf("합치지 않은 커밋 %d개가 있어 지우지 않았습니다", only)
	case was == "":
		return "", lang.Errorf("없는 브랜치이거나 작업 폴더가 쓰고 있어 지우지 않았습니다: %s", name)
	}
	return was, nil
}

// removeTree removes a folder, and follows no link in there. It ends early with the console, which goes on another time.
func removeTree(ctx context.Context, dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if path := filepath.Join(dir, entry.Name()); entry.IsDir() {
			err = errors.Join(err, removeTree(ctx, path))
		} else {
			err = errors.Join(err, fileio.RemoveAll(path))
		}
	}
	if err != nil {
		return err
	}
	return fileio.RemoveAll(dir)
}
