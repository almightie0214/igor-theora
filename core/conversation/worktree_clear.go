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
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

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

// MayClear tells why a worktree has to stay for now.
func (e *Engine) MayClear(ctx context.Context, w store.Worktree) error {
	in, err := e.worksIn(w)
	if err == nil {
		err = e.atRest(in)
	}
	if err != nil {
		return err
	}
	if index, err := openIndex(w.Folder); err == nil { // What is wrong with it is told below.
		if on := e.git.under(index); on != nil {
			return on.kind.stays
		}
	}
	c, err := e.Store.Conversation(in[0].ID)
	if err != nil {
		return err
	}
	_, _, err = e.takes(ctx, c.Project, w.Folder)
	return err
}

func (e *Engine) atRest(in []store.HeldWorktree) error {
	for _, w := range in {
		if e.working(w.ID) {
			return lang.Errorf("일하는 중이라 치울 수 없습니다")
		}
		if slices.ContainsFunc(e.Background(w.ID), func(j Job) bool { return j.EndedAt.IsZero() }) {
			return lang.Errorf("뒤에서 도는 명령이 있어 치울 수 없습니다")
		}
	}
	return nil
}

// merging tells whether a merge, or what is like one, was begun in a checkout and is not finished. git is its Git folder.
func merging(git string) (bool, error) {
	for _, name := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply", "BISECT_LOG"} {
		if _, err := os.Lstat(filepath.Join(git, name)); err == nil {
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
	in, err := e.worksIn(*c.Worktree)
	if err == nil {
		err = e.atRest(in)
	}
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
		err = errors.Join(err, e.notice(w.ID, lang.Say("작업 사본을 치웠습니다. 말을 보내면 다시 만듭니다"), nil))
	}
	return err
}

// ArchiveWorktree clears the worktree of a conversation that is to be archived, unless another works in it too: then the
// conversation takes what is in there along. The caller tells whether it was archived. files counts what only its archive
// will have.
func (e *Engine) ArchiveWorktree(ctx context.Context, id string) (done func(archived bool) error, files int, err error) {
	ctx = context.WithoutCancel(ctx)
	nothing := func(bool) error { return nil }
	all, err := e.Store.Worktrees()
	if err != nil || !slices.ContainsFunc(all, func(w store.HeldWorktree) bool { return w.ID == id && w.State != store.WorktreeCleared }) {
		return nothing, 0, err
	}
	c, err := e.Store.Conversation(id)
	if err != nil {
		return nil, 0, err
	}
	in, err := e.worksIn(*c.Worktree)
	if err != nil {
		return nil, 0, err
	}
	if _, err := os.Stat(c.Project); errors.Is(err, os.ErrNotExist) {
		e.Report(lang.Errorf("프로젝트 폴더가 없어 작업 사본을 치우지 않고 두었습니다 (%s)", c.Worktree.Folder), nil)
		return nothing, 0, nil
	}
	alone := !slices.ContainsFunc(in, func(w store.HeldWorktree) bool { return w.ID != id && !w.Side })
	if c.Worktree.State == store.WorktreeNew {
		// It lets go of a name that another may take meanwhile.
		if alone {
			err = dropNewWorktree(ctx, c)
		}
		return nothing, 0, errors.Join(err, e.Store.LeaveWorktree(id, !alone))
	}
	// Of one that somebody removed, Git still knows the folder and the branch, which go as those of any other.
	if c, err = e.ensureFolder(ctx, id); err != nil {
		if _, there := os.Lstat(c.Worktree.Folder); Stays(err) || !errors.Is(there, os.ErrNotExist) {
			return nil, 0, err
		}
		e.Report(lang.Errorf("작업 사본의 폴더가 없고 다시 만들지도 못해, 브랜치와 Git의 등록을 치우지 못하고 두었습니다 (%s)", c.Worktree.Folder), err)
		return nothing, 0, e.Store.LeaveWorktree(id, !alone)
	}
	if !alone {
		return e.leaveFolder(ctx, c)
	}
	for _, w := range in {
		if w.ID != id && e.halt(w.ID) { // They go with it.
			defer func() { err = errors.Join(err, e.goOn(w.ID)) }()
		}
	}
	return e.putAway(ctx, c, in)
}

// leaveFolder has a conversation take along what is in a worktree in which others go on.
func (e *Engine) leaveFolder(ctx context.Context, c store.Conversation) (done func(archived bool) error, files int, err error) {
	if err := repairLink(ctx, c); err != nil {
		return nil, 0, err
	}
	git, err := gitOf(ctx, c.Project, c.Worktree.Folder)
	if err != nil {
		return nil, 0, err
	}
	u, err := e.Unsaved(ctx, c.Worktree.Folder)
	if err != nil {
		return nil, 0, err
	}
	scope, err := e.scopeOf(ctx, c.Worktree.Folder)
	if err != nil {
		return nil, 0, err
	}
	if err := keepCheckout(ctx, c, scope, git); err != nil {
		return nil, 0, err
	}
	return func(archived bool) error {
		if archived {
			return nil
		}
		return e.Store.RejoinWorktree(c.ID)
	}, u.Files, e.Store.LeaveWorktree(c.ID, true)
}

// putAway takes the folder of a worktree out of the way and keeps what is in there. It takes the folder first, so that
// nobody writes in there what is not kept. That fails when another program is in there. done(false) puts it back, and
// done(true) has it removed.
func (e *Engine) putAway(ctx context.Context, c store.Conversation, in []store.HeldWorktree) (done func(bool) error, files int, err error) {
	release, err := e.holdFolder(ctx, c.Folder)
	if err != nil {
		return nil, 0, err
	}
	defer release()
	folder := c.Worktree.Folder
	if err := repairLink(ctx, c); err != nil {
		return nil, 0, err
	}
	left, err := e.takeFolder(folder)
	if err != nil {
		return nil, 0, err
	}
	defer left()
	scope, git, err := e.takes(ctx, c.Project, folder)
	if err != nil {
		return nil, 0, err
	}
	for _, w := range in {
		e.CloseTerminals(w.ID)
	}
	u, err := e.Unsaved(ctx, folder)
	if err != nil {
		return nil, 0, err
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
	if err := e.renameFolder(folder, w.Trash); err != nil {
		return nil, 0, errors.Join(lang.Errorf("다른 프로그램이 작업 사본의 폴더를 쓰고 있어 치우지 않았습니다 (%s): %w", folder, err), e.giveBack(w))
	}
	for _, one := range in {
		c := c
		c.ID, c.Dir, c.Folder = one.ID, filepath.Join(filepath.Dir(c.Dir), one.ID), w.Trash
		if err := keepCheckout(ctx, c, scope, git); err != nil {
			return nil, 0, errors.Join(lang.Errorf("작업 사본의 변경을 떠 두지 못해 치우지 않았습니다 (%s): %w", folder, err), e.giveBack(w))
		}
	}
	made := c.Worktree.Made()
	if err := e.Store.SetWorktreeKept(w.Trash, made, true); err != nil {
		return nil, 0, errors.Join(err, e.giveBack(w))
	}
	e.FilesChanged(c.Folder)
	return func(gone bool) error {
		if !gone {
			defer e.decide(w.Trash, true)
			release, err := e.holdFolder(ctx, c.Folder)
			if err != nil {
				return err
			}
			defer release()
			if err := e.Store.SetWorktreeKept(w.Trash, made, false); err != nil { // They have a copy each.
				return err
			}
			return e.giveBack(w)
		}
		e.decide(w.Trash, true) // Before the removal looks, which passes over what is not decided.
		e.wg.Go(func() {
			if err := e.RemoveCleared(e.ctx); err != nil && e.ctx.Err() == nil {
				e.Report(lang.Errorf("치운 작업 사본을 다 지우지 못함 · 하루 안에 다시 지웁니다"), err)
			}
		})
		return nil
	}, u.Files, nil
}

// takeFolder keeps the Git of a person out of a worktree while it is cleared, or refuses while that is at work: a commit whose
// folder goes would be lost with its message.
func (e *Engine) takeFolder(folder string) (left func(), err error) {
	index, err := openIndex(folder)
	if err != nil {
		return nil, err
	}
	e.projects.Lock() // What only changes the files or what is staged has ended then.
	defer e.projects.Unlock()
	return func() { e.git.finish(index, gitFailure{}) }, e.git.begin(index, &gitWork{kind: clearing})
}

// decide keeps a folder that was taken out of the way from being removed until it is decided whether it comes back.
func (e *Engine) decide(trash string, decided bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.undecided[trash] = true; decided {
		delete(e.undecided, trash)
	}
}

// giveBack gives the folder of a worktree its name back, for the conversations do not have all that is in there. The caller
// holds the folder.
func (e *Engine) giveBack(w store.ClearedWorktree) error {
	if _, err := os.Lstat(w.Trash); err == nil {
		if err := e.renameFolder(w.Trash, w.Folder); err != nil {
			return stays{lang.Errorf("치우다 만 작업 사본이 %s에 있습니다. 원래 자리(%s)로 돌려놓지 못함: %w", w.Trash, w.Folder, err)}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	e.FilesChanged(fileio.NormalizedPath(w.Folder))
	return e.Store.DropClearedWorktree(w.Trash)
}

// reclaim gives a worktree its folder back that a console took out of the way and stopped before it had kept what is in
// there. The caller holds the folder.
func (e *Engine) reclaim(folder string) error {
	list, err := e.Store.ClearedWorktrees()
	for _, w := range list {
		if !w.Kept && w.Folder == folder {
			return e.giveBack(w)
		}
	}
	return err
}

// renameFolder has what is known of what models could write there go along.
func (e *Engine) renameFolder(from, to string) error {
	e.boxMu.Lock()
	defer e.boxMu.Unlock()
	if err := fileio.Rename(from, to); err != nil {
		return err
	}
	if err := gitops.Renamed(from, to); err != nil {
		return errors.Join(err, fileio.Rename(to, from))
	}
	return nil
}

// keepCheckout keeps all of what goes with a worktree in the folder of a conversation. git is its Git folder.
func keepCheckout(ctx context.Context, c store.Conversation, scope snapshot.Scope, git string) error {
	if err := dropBackup(ctx, c.Dir, keepName); err != nil {
		return err
	}
	return capture(ctx, c, keepName, scope, func(r *snapshot.Repo, ctx context.Context, name string) (snapshot.Turn, error) {
		return r.CaptureCheckout(ctx, name, git)
	})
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
	if !w.Kept {
		release, err := e.holdFolder(ctx, fileio.NormalizedPath(w.Folder))
		if err != nil {
			return err
		}
		defer release()
		return e.reclaim(w.Folder) // Unless a conversation had it brought back meanwhile.
	}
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
