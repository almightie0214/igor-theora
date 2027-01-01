package conversation

import (
	"cmp"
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
	if n, err = roomFor(ctx, project); err != nil {
		return nil, err
	}
	if n.Base, n.Origin, err = startOf(ctx, n.project, a.Branch); err != nil {
		return nil, err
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
	if err := e.keepFiles(ctx, store.Conversation{Folder: project, Dir: n.keep}, (*snapshot.Repo).CaptureFiles); err != nil {
		return nil, errors.Join(err, fileio.RemoveAll(n.keep))
	}
	return n, nil
}

// another plans one more worktree that begins with the same files.
func (n *newWorktree) another(conversations string) (*newWorktree, error) {
	next := &newWorktree{Worktree: n.Worktree, project: n.project, taken: n.taken}
	if n.keep == "" {
		return next, nil
	}
	var err error
	if next.keep, err = os.MkdirTemp(conversations, forkFolder); err != nil {
		return nil, err
	}
	if err := os.CopyFS(next.keep, os.DirFS(n.keep)); err != nil {
		return nil, errors.Join(err, fileio.RemoveAll(next.keep))
	}
	return next, nil
}

// roomFor reads which names are taken in a project whose Git may be run, also by what another computer sent to a remote: a
// branch of the same name would not go there.
func roomFor(ctx context.Context, project string) (n *newWorktree, err error) {
	n = &newWorktree{taken: map[string]bool{}}
	if n.project, err = gitops.PhysicalPath(project); err != nil {
		return nil, err
	}
	if err := gitops.CheckPrograms(ctx, n.project); err != nil {
		return nil, err
	}
	refs, err := readProjectGit(ctx, n.project, nil, "for-each-ref", "--format=%(refname:lstrip=-2)", "refs/heads/"+worktreeBranch, "refs/remotes/*/"+worktreeBranch+"*")
	if err != nil {
		return nil, err
	}
	for name := range strings.Lines(string(refs)) {
		n.taken[strings.ToLower(strings.TrimSuffix(name, "\n"))] = true
	}
	return n, nil
}

var errFilesUnknown = lang.Errorf("이 답 뒤에 바뀐 파일을 떠 두지 못해 그때의 파일을 알 수 없습니다")

// planFork plans a worktree with the files that a conversation had at the end of an answer, and keeps them in dir. The
// first backup of a later turn holds them, for a turn makes it before it changes anything, or else the folder does.
func (e *Engine) planFork(ctx context.Context, c store.Conversation, answer int64, dir string) (*newWorktree, error) {
	if whole, err := e.wholeCheckout(ctx, c.Project); err != nil || !whole {
		return nil, cmp.Or(err, lang.Errorf("Git 저장소가 아니어서 작업 사본을 만들 수 없습니다"))
	}
	seq, settled, at, err := e.Store.LastWordBefore(c.ID, answer)
	if err != nil {
		return nil, err
	}
	if !settled {
		return nil, lang.Errorf("이 답 뒤에 이어서 한 일이 있어 그때의 파일을 알 수 없습니다")
	}
	n, err := roomFor(ctx, c.Project)
	if err != nil {
		return nil, err
	}
	if err := e.keepThen(ctx, c, n, seq, dir); err != nil || c.Worktree == nil {
		return n, err
	}
	pull, err := e.pullOf(c)
	if err != nil {
		return nil, err
	}
	return n, pull.Inherit(ctx, dir, n.Base, at)
}

// keepThen keeps the files that a conversation had before the words after a number.
func (e *Engine) keepThen(ctx context.Context, c store.Conversation, n *newWorktree, seq int, dir string) error {
	later, err := e.backupAfter(c, seq)
	if err == nil && later == nil {
		if err := e.keepLatest(ctx, c, n, dir); err != nil {
			return err
		}
		later, err = e.backupAfter(c, seq) // A turn may have begun to change files meanwhile.
	}
	if err != nil || later == nil {
		return err
	}
	turn, err := readTurn(c.Dir, *later)
	if err == nil && turn.Head == "" {
		err = errFilesUnknown
	}
	if err != nil {
		return err
	}
	n.Base, n.Origin = turn.Head, strings.TrimPrefix(turn.Branch, "refs/heads/")
	return copyKept(ctx, c, later.name, filesAlone(turn), dir)
}

// backupAfter finds the backup that holds all files as they were after a turn. None says that they have not changed since.
func (e *Engine) backupAfter(c store.Conversation, seq int) (*backup, error) {
	later, err := e.backTo(c, seq+1)
	later = slices.DeleteFunc(later, func(b backup) bool { return b.outside }) // These lie elsewhere, or where Git ignores them.
	if errors.Is(err, errNoBackup) || len(later) > 1 || len(later) == 1 && later[0].files {
		return nil, errFilesUnknown
	}
	if err != nil || len(later) == 0 {
		return nil, err
	}
	return &later[0], nil
}

// keepLatest keeps the files that are in the folder of a conversation, or are to be when it is made.
func (e *Engine) keepLatest(ctx context.Context, c store.Conversation, n *newWorktree, dir string) (err error) {
	if w := c.Worktree; w != nil && w.State != store.WorktreeMade {
		n.Base, n.Origin = w.Base, w.Origin
		left, err := e.remainsOf(c)
		if err != nil || left.kept == nil {
			return err
		}
		if left.kept.Head != "" {
			n.Base = left.kept.Head
		}
		c.Dir = left.dir
		return copyKept(ctx, c, keepName, filesAlone(*left.kept), dir)
	}
	folder, err := gitops.PhysicalPath(c.Folder)
	if err != nil {
		return err
	}
	if n.Base, n.Origin, err = startOf(ctx, folder, ""); err != nil {
		return err
	}
	c.Dir = dir
	return e.keepFiles(ctx, c, (*snapshot.Repo).CaptureFiles)
}

// keptTurn reads what the folder of a conversation is to begin with, nil for the files of a commit alone.
func keptTurn(dir string) (*snapshot.Turn, error) {
	kept, err := backupsNamed(dir, keepName)
	if err != nil || len(kept) == 0 {
		return nil, err
	}
	turn, err := readTurn(dir, kept[0])
	return &turn, err
}

func filesAlone(turn snapshot.Turn) snapshot.Turn {
	return snapshot.Turn{Tree: turn.Tree, Work: turn.Work, Excludes: turn.Excludes}
}

// copyKept takes a backup over as what a worktree begins with.
func copyKept(ctx context.Context, c store.Conversation, name string, turn snapshot.Turn, dir string) error {
	r, err := snapshot.Open(ctx, c.Project, filepath.Join(dir, "turns.git"), "refs/snapshots/"+keepName, turn.Excludes)
	if err != nil {
		return err
	}
	if err := r.CopyTurn(ctx, filepath.Join(c.Dir, "turns.git"), name, turn); err != nil {
		return err
	}
	return writeTurn(dir, keepName, turn)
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
func (e *Engine) keepFiles(ctx context.Context, c store.Conversation, take capturing) error {
	scope, err := e.scopeOf(ctx, c.Folder)
	if err != nil {
		return err
	}
	return capture(ctx, c, keepName, scope, take)
}

func (e *Engine) scopeOf(ctx context.Context, folder string) (snapshot.Scope, error) {
	protect, err := e.protectedPaths(folder)
	if err != nil {
		return snapshot.Scope{}, err
	}
	return snapshot.ScopeOf(ctx, folder, protect...)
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

// EnsureFolder makes the folder that a conversation has for itself, if it is not there.
func (e *Engine) EnsureFolder(ctx context.Context, id string) error {
	_, err := e.ensureFolder(ctx, id)
	return err
}

// ensureFolder has the folder of a conversation there before anything reads or runs in it. Of one that is there it asks
// nothing of Git.
func (e *Engine) ensureFolder(ctx context.Context, id string) (c store.Conversation, err error) {
	if c, err = e.Store.Conversation(id); err != nil || c.Worktree == nil {
		return c, err
	}
	release, err := e.holdFolder(ctx, c.Folder)
	if err != nil {
		return c, err
	}
	defer release()
	c, err = e.Store.Conversation(id) // Another session, or a conversation in the same folder, may have made it.
	if err == nil {
		err = e.makeFolder(ctx, c)
	}
	if err != nil {
		return c, err
	}
	return e.Store.Conversation(id)
}

func (e *Engine) makeFolder(ctx context.Context, c store.Conversation) error {
	_, err := os.Stat(c.Worktree.Folder)
	gone := errors.Is(err, os.ErrNotExist)
	if err != nil && !gone {
		return err
	}
	if c.Worktree.State == store.WorktreeMade {
		if gone {
			if err := e.reclaim(c.Worktree.Folder); err != nil {
				return err
			}
			_, err := os.Stat(c.Worktree.Folder)
			gone = err != nil
		}
		if !gone {
			return e.forgetCopy(ctx, c)
		}
	}
	left, err := e.remainsOf(c)
	switch {
	case err != nil:
		return err
	case c.Worktree.State == store.WorktreeNew:
		if err := e.makeWorktree(ctx, c, left); err != nil {
			return noFolder{lang.Errorf("작업 사본을 만들지 못함 (%s): %w", c.Worktree.Folder, err)}
		}
	case c.Worktree.State == store.WorktreeCleared || left.kept != nil:
		if err := e.restoreWorktree(ctx, c, left); err != nil {
			return lang.Errorf("작업 사본을 다시 만들지 못함: %w", err)
		}
	default:
		return e.remakeWorktree(ctx, c)
	}
	return nil
}

// holdFolder has one at a time make or remove a worktree. Conversations that work in the same one may all ask for it.
func (e *Engine) holdFolder(ctx context.Context, folder string) (release func(), err error) {
	for {
		e.mu.Lock()
		held := e.making[folder]
		if held == nil {
			held = make(chan struct{})
			e.making[folder] = held
			e.mu.Unlock()
			return func() {
				e.mu.Lock()
				defer e.mu.Unlock()
				delete(e.making, folder)
				close(held)
			}, nil
		}
		e.mu.Unlock()
		select {
		case <-held:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// makeWorktree begins anew each time, for nobody has written in the folder before it is made.
func (e *Engine) makeWorktree(ctx context.Context, c store.Conversation, left remains) error {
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
	if err := e.fillWorktree(ctx, project, c); err != nil {
		return err
	}
	if left.kept != nil {
		if err := restoreKept(ctx, c, left); err != nil {
			return err
		}
		pull, err := e.pullOf(c)
		if err != nil {
			return err
		}
		if err := pull.Begin(ctx); err != nil {
			return err
		}
	}
	if err := e.Store.WorktreeMade(*w); err != nil {
		return err
	}
	e.FilesChanged(c.Folder)
	if err := e.tellFolder(c, lang.Say("작업 사본을 만들었습니다 · %s", w.Branch), ""); err != nil {
		return err
	}
	return dropCopies(ctx, c, left)
}

// restoreKept puts the files that are left of a worktree into the folder of a conversation.
func restoreKept(ctx context.Context, c store.Conversation, left remains) error {
	c.Dir = left.dir
	files, turn, err := openTurn(ctx, c, backup{name: keepName})
	if err != nil {
		return err
	}
	return files.RestoreFiles(ctx, turn)
}

// tellFolder writes down that a folder was made. The assistant hears where it works now when what it has read tells of
// another, or of one that had more in it.
func (e *Engine) tellFolder(c store.Conversation, line, first string) error {
	if _, err := os.Stat(filepath.Join(c.Dir, "transcript.jsonl")); err == nil {
		instruction := first + worktreeInput(c) + lang.Say("요약할 때도 이 폴더에서 일한다는 것을 남긴다.\n")
		return e.Store.ConversationEvent(c.ID, "notice", "turn", line, map[string]string{"text": instruction, "shown": line})
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return e.notice(c.ID, line, nil)
}

// remakeWorktree brings back the last commit after someone removed the folder. What Git still knows of it tells which one.
func (e *Engine) remakeWorktree(ctx context.Context, c store.Conversation) error {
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
		err = e.fillWorktree(ctx, project, c)
	}
	if err != nil { // The next try finds no folder again.
		return lang.Errorf("작업 사본을 다시 만들지 못함 (%s): %w", w.Folder, errors.Join(err, fileio.RemoveAll(w.Folder)))
	}
	e.FilesChanged(c.Folder)
	line := lang.Say("작업 사본의 폴더가 없어 마지막 커밋으로 다시 만들었습니다")
	turns, err := backups(c.Dir)
	if err != nil {
		return err
	}
	if len(turns) > 0 {
		line = lang.Say("작업 사본의 폴더가 없어 마지막 커밋으로 다시 만들었습니다. 그 전의 파일은 되감기로 볼 수 있습니다")
	}
	return e.notice(c.ID, line, nil)
}

// fillWorktree puts the files of its commit into a new checkout, and those of the project that Git ignores.
func (e *Engine) fillWorktree(ctx context.Context, project string, c store.Conversation) error {
	folder := c.Worktree.Folder
	e.closeToModels(folder)
	if _, err := projectGit(ctx, folder, nil, "read-tree", "--reset", "-u", "HEAD"); err != nil {
		return err
	}
	protect, err := e.protectedPaths(project)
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
		_, err := os.Stat(filepath.Join(c.Dir, "transcript.jsonl"))
		if w.State != store.WorktreeNew || c.Status != "error" || !errors.Is(err, os.ErrNotExist) { // A fork has read of the files that it was to have.
			return lang.Errorf("이미 시작한 대화의 폴더는 바꿀 수 없습니다")
		}
		if err := e.Store.DropWorktree(*w); err != nil {
			return err
		}
		// Words are waiting for an answer that needs none of it.
		ctx := context.WithoutCancel(ctx)
		if err := errors.Join(dropNewWorktree(ctx, c), dropBackup(ctx, c.Dir, keepName)); err != nil {
			if err := e.notice(id, lang.Say("만들다 만 작업 사본을 지우지 못함 (%s): %w", w.Folder, err), nil); err != nil {
				return err
			}
		}
	}
	return e.Retry(id)
}

// dropNewWorktree removes the folder of a worktree that was never made. Its branch goes unless it has commits of its own.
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
	return errors.Join(err, there)
}

// worktreeInput tells the assistant where it works.
func worktreeInput(c store.Conversation) string {
	w := c.Worktree
	if w == nil {
		return ""
	}
	text := lang.Say("일하는 폴더는 %s이다. %s의 작업 사본이고 브랜치는 %s이다. 원래 폴더의 파일은 고치지 않는다. Git이 무시하는 폴더(예: node_modules)는 없으니 필요하면 설치한다. .env처럼 Git이 무시하는 파일을 고친 것은 원래 폴더로 옮겨지지 않으니 고쳤으면 사람에게 말한다. 셸에서 브랜치·태그 지우기, git config, git gc는 되지 않는다. 커밋 뒤에 packed-refs.lock을 만들지 못했다고 나와도 커밋은 된 것이다. Task를 등록할 때 base는 원래 폴더가 꺼내 놓은 브랜치로 한다. 이 작업 사본의 변경은 Task에 들어가지 않는다.\n", w.Folder, c.Project, w.Branch)
	if _, err := os.Stat(filepath.Join(w.Folder, ".gitmodules")); err == nil {
		text += lang.Say("하위 모듈의 폴더는 비어 있다.\n")
	}
	return text
}
