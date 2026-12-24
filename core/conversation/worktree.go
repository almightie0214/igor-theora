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
	"github.com/almightie0214/igor-theora/core/taskloop"
)

const (
	// worktreeBranch begins the name of the branch of a conversation's worktree. Going back moves no branch named so.
	worktreeBranch = "theora/"
	// keepName is the copy of the files that a worktree begins with, in the folder of its conversation.
	keepName = "keep"
)

// newWorktree is a worktree whose conversation has no number yet.
type newWorktree struct {
	store.Worktree
	project string          // as the disk spells it
	taken   map[string]bool // branches, in lower case
	keep    string          // a folder that holds what is not committed, empty for none
}

// planWorktree reads all that needs time or may fail before the conversation is written down. branch is the one that the
// project has checked out.
func (e *Engine) planWorktree(ctx context.Context, project, branch, conversations string, a store.Apart) (n *newWorktree, err error) {
	if branch == "" {
		return nil, lang.Errorf("Git 저장소가 아니어서 작업 사본을 만들 수 없습니다")
	}
	if a.Changes && a.Branch != "" {
		return nil, lang.Errorf("커밋하지 않은 변경은 지금 브랜치에서 시작할 때만 함께 넣을 수 있습니다")
	}
	n = &newWorktree{taken: map[string]bool{}}
	if n.project, err = gitops.PhysicalPath(project); err != nil {
		return nil, err
	}
	if err := gitops.CheckPrograms(ctx, n.project); err != nil {
		return nil, err
	}
	if n.Base, n.Origin, err = startOf(ctx, n.project, a.Branch); err != nil {
		return nil, err
	}
	refs, err := readProjectGit(ctx, n.project, nil, "for-each-ref", "--format=%(refname:lstrip=2)", "refs/heads/"+worktreeBranch)
	if err != nil {
		return nil, err
	}
	for name := range strings.Lines(string(refs)) {
		n.taken[strings.ToLower(strings.TrimSuffix(name, "\n"))] = true
	}
	if !a.Changes {
		return n, nil
	}
	if err := os.MkdirAll(conversations, 0o700); err != nil {
		return nil, err
	}
	if n.keep, err = os.MkdirTemp(conversations, forkFolder); err != nil {
		return nil, err
	}
	if err := e.keepFiles(ctx, store.Conversation{Folder: project, Dir: n.keep}); err != nil {
		return nil, errors.Join(err, fileio.RemoveAll(n.keep))
	}
	return n, nil
}

// startOf finds the commit of a branch, or without a name the one in use and the branch that leads there.
func startOf(ctx context.Context, project, name string) (commit, branch string, err error) {
	if name != "" {
		for _, place := range []string{"refs/heads/", "refs/remotes/"} {
			if commit, err = commitID(ctx, project, place+name); commit != "" || err != nil {
				return commit, name, err
			}
		}
		return "", "", lang.Errorf("%s 브랜치가 없습니다", name)
	}
	if commit, err = commitID(ctx, project, "HEAD"); err != nil {
		return "", "", err
	}
	if commit == "" {
		return "", "", lang.Errorf("커밋이 없는 저장소라 작업 사본을 만들 수 없습니다")
	}
	on, err := readProjectGit(ctx, project, nil, "branch", "--show-current")
	return commit, strings.TrimSuffix(string(on), "\n"), err
}

// keepFiles copies the files of a folder for a worktree to begin with.
func (e *Engine) keepFiles(ctx context.Context, c store.Conversation) error {
	protect, err := e.protectedPaths(c.Folder)
	if err != nil {
		return err
	}
	tracked, err := snapshot.TrackedFiles(ctx, c.Folder)
	if err != nil {
		return err
	}
	excludes, err := snapshot.OutsideFolders(ctx, c.Folder, tracked, protect...)
	if err != nil {
		return err
	}
	return capture(ctx, c, keepName, excludes, slices.Values(tracked), false)
}

// take claims the first free name for the conversation. The empty folder keeps another console from taking it too.
func (n *newWorktree) take(id string) (store.Worktree, error) {
	parent := n.project + ".worktrees"
	if err := os.MkdirAll(parent, 0o777); err != nil {
		return n.Worktree, lang.Errorf("작업 사본을 둘 폴더를 만들지 못함: %w", err)
	}
	for count := 1; ; count++ {
		name := id
		if count > 1 {
			name += "-" + strconv.Itoa(count)
		}
		if n.taken[strings.ToLower(worktreeBranch+name)] {
			continue
		}
		folder := filepath.Join(parent, name)
		if err := os.Mkdir(folder, 0o777); errors.Is(err, os.ErrExist) {
			continue
		} else if err != nil {
			return n.Worktree, errors.Join(lang.Errorf("작업 사본을 둘 폴더를 만들지 못함: %w", err), removeEmpty(parent))
		}
		n.Folder, n.Branch = folder, worktreeBranch+name
		return n.Worktree, nil
	}
}

// begin moves what the worktree begins with to the folder of the conversation.
func (n *newWorktree) begin(dir string) error {
	if n.keep == "" {
		return nil
	}
	return fileio.Rename(filepath.Join(n.keep, "turns.git"), filepath.Join(dir, "turns.git"))
}

// end drops what is not needed any more, all of it when there is no conversation after all.
func (n *newWorktree) end(made bool) (err error) {
	if n.keep != "" {
		err = fileio.RemoveAll(n.keep)
	}
	if !made && n.Folder != "" {
		err = errors.Join(err, removeEmpty(n.Folder), removeEmpty(filepath.Dir(n.Folder)))
	}
	return err
}

// removeEmpty removes a folder unless something is in it.
func removeEmpty(dir string) error {
	if err := os.Remove(dir); err != nil && !errors.Is(err, os.ErrExist) && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// noFolder is that a conversation did not get the worktree it was to have. It can go on in the folder of the project.
type noFolder struct{ error }

func (e noFolder) Unwrap() error { return e.error }

// ensureFolder has the folder of the conversation there before anything reads or runs in it. Of one that is there it asks
// nothing of Git.
func (l *live) ensureFolder(ctx context.Context) error {
	if l.c.Worktree == nil {
		return nil
	}
	c, err := l.Store.Conversation(l.c.ID) // An earlier session may have made it.
	if err != nil {
		return err
	}
	kept, err := backupsNamed(c.Dir, keepName)
	if err != nil {
		return err
	}
	if !c.Worktree.Made {
		if err := l.makeWorktree(ctx, c, kept); err != nil {
			return noFolder{lang.Errorf("작업 사본을 만들지 못함 (%s): %w", c.Worktree.Folder, err)}
		}
		return nil
	}
	if _, err := os.Stat(c.Worktree.Folder); errors.Is(err, os.ErrNotExist) {
		return l.remakeWorktree(ctx, c)
	} else if err != nil {
		return err
	}
	if len(kept) > 0 { // The files have changed since.
		return dropBackup(ctx, c.Dir, keepName)
	}
	return nil
}

// makeWorktree begins anew each time, for nobody has written in the folder before it is made.
func (l *live) makeWorktree(ctx context.Context, c store.Conversation, kept []backup) error {
	w := c.Worktree
	project, err := gitops.PhysicalPath(c.Project)
	if err != nil {
		return err
	}
	if err := clearWorktree(ctx, project, w.Folder); err != nil {
		return err
	}
	if _, err := projectGit(ctx, project, nil, "worktree", "add", "--no-checkout", "-B", w.Branch, w.Folder, w.Base); err != nil {
		return err
	}
	if err := l.fillWorktree(ctx, project, c); err != nil {
		return err
	}
	for _, b := range kept {
		files, turn, err := openTurn(ctx, c, b)
		if err != nil {
			return err
		}
		if err := files.RestoreFiles(ctx, turn); err != nil {
			return err
		}
	}
	if err := l.Store.SetWorktreeMade(c.ID, true); err != nil {
		return err
	}
	l.FilesChanged(c.Folder)
	if err := l.notice(c.ID, lang.Textf("작업 사본을 만들었습니다 · %s", w.Branch), nil); err != nil {
		return err
	}
	if len(kept) > 0 {
		return dropBackup(ctx, c.Dir, keepName)
	}
	return nil
}

// remakeWorktree brings back the last commit after someone removed the folder. What Git still knows of it tells which one.
func (l *live) remakeWorktree(ctx context.Context, c store.Conversation) error {
	w := c.Worktree
	project, err := gitops.PhysicalPath(c.Project)
	if err != nil {
		return err
	}
	known, err := knownWorktree(ctx, project, w.Folder)
	if err != nil {
		return err
	}
	if known {
		// It writes the link of a folder that lost it, and leaves on which commit it is.
		if err := os.MkdirAll(w.Folder, 0o777); err != nil {
			return err
		}
		_, err = projectGit(ctx, project, nil, "worktree", "repair")
	} else {
		add := []string{"worktree", "add", "--no-checkout"}
		tip, there := commitID(ctx, project, "refs/heads/"+w.Branch)
		if there != nil {
			return there
		}
		if tip == "" {
			add = append(add, "-b", w.Branch, w.Folder, w.Base)
		} else {
			add = append(add, w.Folder, w.Branch)
		}
		_, err = projectGit(ctx, project, nil, add...)
	}
	if err == nil {
		err = l.fillWorktree(ctx, project, c)
	}
	if err != nil { // The next try finds no folder again.
		return lang.Errorf("작업 사본을 다시 만들지 못함 (%s): %w", w.Folder, errors.Join(err, fileio.RemoveAll(w.Folder)))
	}
	l.FilesChanged(c.Folder)
	line := lang.Textf("작업 사본의 폴더가 없어 마지막 커밋으로 다시 만들었습니다")
	turns, err := backups(c.Dir)
	if err != nil {
		return err
	}
	if len(turns) > 0 {
		line = lang.Textf("작업 사본의 폴더가 없어 마지막 커밋으로 다시 만들었습니다. 그 전의 파일은 되감기로 볼 수 있습니다")
	}
	return l.notice(c.ID, line, nil)
}

// fillWorktree puts the files of its commit into a new checkout, and those of the project that Git ignores.
func (l *live) fillWorktree(ctx context.Context, project string, c store.Conversation) error {
	folder := c.Worktree.Folder
	l.closeToModels(folder)
	if _, err := projectGit(ctx, folder, nil, "read-tree", "--reset", "-u", "HEAD"); err != nil {
		return err
	}
	protect, err := l.protectedPaths(project)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return err
	}
	defer root.Close()
	_, err = taskloop.CopyLocalFiles(ctx, project, root, func(name string) bool { return !snapshot.Covers(protect, name) })
	return err
}

// closeToModels has the open sandboxes of the repository give way to ones that leave the Git settings of a new checkout alone.
func (e *Engine) closeToModels(folder string) {
	link, err := permission.ReadLink(folder)
	e.boxMu.Lock()
	defer e.boxMu.Unlock()
	if e.refreshWorkers(folder); err == nil && link.Own != "" {
		e.refreshWorkers(link.Own)
	}
}

// clearWorktree removes a folder and what Git knows of it. Git is not to remove the files: it may follow a link in there.
func clearWorktree(ctx context.Context, project, folder string) error {
	if err := fileio.RemoveAll(folder); err != nil {
		return err
	}
	known, err := knownWorktree(ctx, project, folder)
	if err != nil || !known {
		return err
	}
	_, err = projectGit(ctx, project, nil, "worktree", "remove", "--force", folder)
	return err
}

func knownWorktree(ctx context.Context, project, folder string) (bool, error) {
	list, err := gitops.Checkouts(ctx, project)
	return slices.ContainsFunc(list, func(c gitops.Checkout) bool {
		return fileio.NormalizedPath(c.Folder) == fileio.NormalizedPath(folder)
	}), err
}

// WorkInProject has a conversation whose worktree could not be made go on in the folder of the project. Nothing has been
// read or written for it yet.
func (e *Engine) WorkInProject(ctx context.Context, id string) error {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	if w := c.Worktree; w != nil {
		if w.Made || c.Status != "error" {
			return lang.Errorf("이미 시작한 대화의 폴더는 바꿀 수 없습니다")
		}
		if err := e.Store.DropWorktree(id); err != nil {
			return err
		}
		// Words are waiting for an answer that needs none of it.
		if err := dropNewWorktree(context.WithoutCancel(ctx), c); err != nil {
			if err := e.notice(id, lang.Textf("만들다 만 작업 사본을 지우지 못함 (%s): %w", w.Folder, err), nil); err != nil {
				return err
			}
		}
	}
	return e.Retry(id)
}

// dropNewWorktree removes all of a worktree that was never made. Its branch goes unless it has commits of its own.
func dropNewWorktree(ctx context.Context, c store.Conversation) error {
	w := c.Worktree
	project, err := gitops.PhysicalPath(c.Project)
	if err != nil {
		return err
	}
	if err := clearWorktree(ctx, project, w.Folder); err != nil {
		return err
	}
	err = removeEmpty(filepath.Dir(w.Folder))
	tip, there := commitID(ctx, project, "refs/heads/"+w.Branch)
	if there == nil && tip == w.Base {
		_, there = projectGit(ctx, project, nil, "update-ref", "-d", "refs/heads/"+w.Branch, w.Base)
	}
	kept, left := backupsNamed(c.Dir, keepName)
	if len(kept) > 0 {
		left = dropBackup(ctx, c.Dir, keepName)
	}
	return errors.Join(err, there, left)
}

// worktreeInput tells the assistant where it works.
func (l *live) worktreeInput() string {
	w := l.c.Worktree
	if w == nil {
		return ""
	}
	text := "이 폴더는 " + l.c.Project + "의 작업 사본이고 브랜치는 " + w.Branch + "이다. 원래 폴더의 파일은 고치지 않는다. " +
		"Git이 무시하는 폴더(예: node_modules)는 없으니 필요하면 설치한다. .env처럼 Git이 무시하는 파일을 고친 것은 원래 폴더로 옮겨지지 않으니 고쳤으면 사람에게 말한다. " +
		"셸에서 브랜치·태그 지우기, git config, git gc는 되지 않는다. 커밋 뒤에 packed-refs.lock을 만들지 못했다고 나와도 커밋은 된 것이다.\n"
	if _, err := os.Stat(filepath.Join(w.Folder, ".gitmodules")); err == nil {
		text += "하위 모듈의 폴더는 비어 있다.\n"
	}
	return text
}
