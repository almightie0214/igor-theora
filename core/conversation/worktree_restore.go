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

// returning is where a cleared worktree is made again.
type returning struct {
	store.Worktree
	head string // the commit
	on   string // the branch to be on, empty for none
	made bool   // which is made for it
}

// restoreWorktree makes a worktree again with all that is left of it, or as it was to begin when it was never made. All go
// on in there that had no more. It moves no branch, and leaves alone a folder that took its place meanwhile.
func (e *Engine) restoreWorktree(ctx context.Context, c store.Conversation, left remains) error {
	project, err := gitops.PhysicalPath(c.Project)
	if err != nil {
		return err
	}
	if left.kept != nil && left.kept.Staged != "" {
		if err := snapshot.ReturnCheckout(ctx, project, filepath.Join(left.dir, "turns.git"), keepName, *left.kept); err != nil {
			return err
		}
	}
	to, err := e.placeFor(ctx, project, left)
	if err != nil {
		return err
	}
	add := []string{"worktree", "add", "--no-checkout"}
	switch {
	case to.on == "":
		add = append(add, "--detach", to.Folder, to.head)
	case to.made:
		add = append(add, "-b", to.on, to.Folder, to.head)
	default:
		add = append(add, to.Folder, to.on)
	}
	if _, err := projectGit(ctx, project, nil, add...); err != nil {
		return err
	}
	was := left.Worktree
	c.Worktree, c.Folder = &to.Worktree, fileio.NormalizedPath(to.Folder)
	err = e.fillAgain(ctx, project, c, left)
	if err == nil {
		err = e.Store.WorktreeAgain(left.of, left.goOn(), to.Worktree)
	}
	if err != nil {
		ctx := context.WithoutCancel(ctx)
		err = errors.Join(err, clearWorktree(ctx, project, to.Folder))
		if to.made {
			_, drop := projectGit(ctx, project, nil, "update-ref", "-d", "refs/heads/"+to.on, to.head)
			err = errors.Join(err, drop)
		}
		return err
	}
	e.FilesChanged(c.Folder)
	line := lang.Say("작업 사본을 다시 만들었습니다 · %s", to.Branch)
	if to.Branch != was.Branch {
		line = lang.Say("%s 브랜치가 그사이 바뀌었거나 다른 폴더에서 쓰여 새 브랜치로 작업 사본을 다시 만들었습니다 · %s", was.Branch, to.Branch)
	}
	if err := e.tellFolder(c, line, lang.Say("치웠던 작업 폴더를 다시 만들었다. 커밋하지 않은 변경은 그대로 있다. ")); err != nil {
		return err
	}
	if late := left.late(); len(late) > 0 {
		e.shareAlike(ctx, left.id, late)
	}
	return dropCopies(ctx, c, left)
}

// fillAgain puts the kept files in, and stages what was staged.
func (e *Engine) fillAgain(ctx context.Context, project string, c store.Conversation, left remains) error {
	if left.kept == nil || left.kept.Staged == "" {
		if err := e.fillWorktree(ctx, project, c); err != nil || left.kept == nil {
			return err
		}
		return restoreKept(ctx, c, left)
	}
	e.closeToModels(c.Worktree.Folder)
	if _, err := projectGit(ctx, c.Worktree.Folder, nil, "read-tree", "--reset", "-u", "HEAD"); err != nil {
		return err
	}
	if err := restoreKept(ctx, c, left); err != nil {
		return err
	}
	_, err := projectGit(ctx, c.Worktree.Folder, nil, "read-tree", "--reset", left.kept.Staged)
	return err
}

// placeFor finds the branch and a free name for a worktree. It goes back on the branch that it was on if that one is still
// where it was and no other folder is on it, or is gone because others have all of it.
func (e *Engine) placeFor(ctx context.Context, project string, left remains) (to returning, err error) {
	w := left.Worktree
	room, err := roomFor(ctx, project)
	if err != nil {
		return to, err
	}
	list, err := gitops.Checkouts(ctx, project)
	if err != nil {
		return to, err
	}
	to, own, err := branchFor(ctx, project, w, left.kept, list)
	if err != nil {
		return to, err
	}
	all, err := e.Store.Worktrees()
	if err != nil {
		return to, err
	}
	// Of one whose folder is gone, somebody is to get it back.
	taken := func(folder string) bool {
		return slices.ContainsFunc(list, func(c gitops.Checkout) bool {
			return fileio.NormalizedPath(c.Folder) == fileio.NormalizedPath(folder) && folder != w.Folder
		}) || slices.ContainsFunc(all, func(other store.HeldWorktree) bool {
			return other.State != store.WorktreeCleared && other.Folder == folder && !slices.Contains(left.ids(), other.ID)
		})
	}
	for n := 1; ; n++ {
		name := filepath.Base(w.Folder)
		if n > 1 {
			name += "-" + strconv.Itoa(n)
		}
		to.Folder = filepath.Join(filepath.Dir(w.Folder), name)
		if _, err := os.Lstat(to.Folder); err != nil && !errors.Is(err, os.ErrNotExist) {
			return to, err
		} else if err == nil || own && room.taken[strings.ToLower(worktreeBranch+name)] || taken(to.Folder) {
			continue
		}
		if own {
			to.on, to.made, to.Branch = worktreeBranch+name, true, worktreeBranch+name
		}
		return to, errors.Join(os.MkdirAll(filepath.Dir(to.Folder), 0o777), forgetGone(ctx, project, to.Folder))
	}
}

// branchFor tells which branch a cleared worktree goes back on, or that it needs a new one of its own.
func branchFor(ctx context.Context, project string, w store.Worktree, kept *snapshot.Turn, list []gitops.Checkout) (to returning, own bool, err error) {
	to = returning{Worktree: w, head: w.Base, on: w.Branch}
	if kept != nil && kept.Head != "" {
		to.head, to.on = kept.Head, strings.TrimPrefix(kept.Branch, "refs/heads/")
	}
	if to.on == "" {
		return to, false, nil
	}
	tip, err := commitID(ctx, project, "refs/heads/"+to.on)
	if err != nil {
		return to, false, err
	}
	if to.made = tip == ""; to.made {
		return to, false, nil
	}
	if kept == nil {
		to.head = tip
	}
	return to, tip != to.head || slices.ContainsFunc(list, func(c gitops.Checkout) bool {
		return c.Branch == "refs/heads/"+to.on && !gone(c.Folder, w.Folder)
	}), nil
}

// gone tells whether a checkout that Git still knows is the cleared one itself.
func gone(folder, cleared string) bool {
	if fileio.NormalizedPath(folder) != fileio.NormalizedPath(cleared) {
		return false
	}
	_, err := os.Lstat(folder)
	return errors.Is(err, os.ErrNotExist)
}
