package conversation

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// AtWork is a conversation or Task that a model works on.
type AtWork struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// SwitchBranch puts a project on another branch: one that is there, one of a remote, or with create a new one from here.
// While a model works in the same folder it does not, for all its files would change under it, and tells who does.
func (e *Engine) SwitchBranch(ctx context.Context, repo, name string, create bool) ([]AtWork, error) {
	dir, err := fileio.ResolveLinks(repo)
	if err != nil {
		return nil, err
	}
	index, err := openIndex(dir)
	if err != nil {
		return nil, err
	}
	args, err := switchTo(ctx, index.top, name, create)
	if err != nil {
		return nil, err
	}
	// Half a checkout would be left if it ended with the request.
	ctx = context.WithoutCancel(ctx)
	e.projects.Lock()
	defer e.projects.Unlock()
	if err := e.commits.free(index); err != nil {
		return nil, err
	}
	here, busy, err := e.inRepository(index)
	if err != nil || len(busy) > 0 {
		return busy, err
	}
	if !create {
		if err := index.leavable(ctx); err != nil {
			return nil, err
		}
	}
	cmd, err := gitops.ProjectCommand(ctx, index.top, args...)
	if err != nil {
		return nil, err
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, errors.New(strings.TrimSpace(string(out)))
	}
	for _, project := range here {
		e.FilesChanged(project)
	}
	return nil, nil
}

// switchTo names the branch for git switch. A name that is none never reaches it. Of a file that Git ignores the only copy
// may be here, so Git must not write over one. Without --quiet it lists what is not committed, for which it runs Git in the
// submodules too, with their settings.
func switchTo(ctx context.Context, top, name string, create bool) ([]string, error) {
	command := []string{"switch", "--quiet", "--no-overwrite-ignore"}
	if create {
		if _, err := readProjectGit(ctx, top, nil, "check-ref-format", "refs/heads/"+name); err != nil || strings.HasPrefix(name, "-") {
			return nil, errors.Join(ctx.Err(), lang.Errorf("브랜치 이름으로 쓸 수 없습니다: %s", name))
		}
		return append(command, "--create", name), nil
	}
	refs, err := readProjectGit(ctx, top, nil, "for-each-ref", "--format=%(refname)", "refs/heads", "refs/remotes")
	if err != nil {
		return nil, err
	}
	list := strings.Split(string(refs), "\n")
	if slices.Contains(list, "refs/heads/"+name) {
		return append(command, "--no-guess", name), nil
	}
	if slices.Contains(list, "refs/remotes/"+name) {
		return append(command, "--track", name), nil
	}
	return nil, lang.Errorf("%s 브랜치가 없습니다", name)
}

// leavable refuses to go from commits that nothing names: made on no branch, they are found by nobody after that, and Git
// deletes them some day. A new branch from here keeps them.
func (x projectIndex) leavable(ctx context.Context) error {
	branch, err := readProjectGit(ctx, x.top, nil, "branch", "--show-current")
	if err != nil || len(branch) > 0 {
		return err
	}
	named, err := readProjectGit(ctx, x.top, nil, "for-each-ref", "--count=1", "--contains=HEAD", "refs/heads", "refs/remotes", "refs/tags")
	if err != nil || len(named) > 0 {
		return err
	}
	id, err := readProjectGit(ctx, x.top, nil, "rev-parse", "--short", "HEAD")
	return errors.Join(err, lang.Errorf("지금 커밋(%s)은 어느 브랜치에도 없어 여기서 떠나면 찾을 수 없게 됩니다. 새 이름을 적어 여기서 브랜치를 먼저 만드세요", strings.TrimSpace(string(id))))
}

// inRepository names the projects that lie in a repository, and what a model works on there.
func (e *Engine) inRepository(index projectIndex) (here []string, busy []AtWork, err error) {
	here, conversations, tasks, err := e.attendedIn(index.sameRepository)
	for _, c := range conversations {
		if e.working(c.ID) {
			busy = append(busy, AtWork{c.ID, c.Title})
		}
	}
	for _, t := range tasks {
		if t.Display == "running" || t.Display == "landing" {
			busy = append(busy, AtWork{t.ID, t.Title})
		}
	}
	return here, busy, err
}

func (x projectIndex) sameRepository(dir string) bool {
	at, err := openIndex(dir)
	return err == nil && at.repository() == x.repository()
}

// sharesFiles tells whether one of two folders is in a submodule of the other's repository, whose files go back with it.
func (x projectIndex) sharesFiles(dir string) bool {
	at, err := openIndex(dir)
	return err == nil && (x.hasSubmodule(at.top) || at.hasSubmodule(x.top))
}

// hasSubmodule tells whether a repository is a submodule, or in one.
func (x projectIndex) hasSubmodule(top string) bool {
	for top != "" && top != x.top && inside(x.top, top) {
		rel, err := filepath.Rel(x.top, top)
		if err != nil {
			return false
		}
		e, err := projectIndex{x.top, "."}.entry(context.Background(), filepath.ToSlash(rel))
		if err == nil && e.Mode == submoduleMode {
			return true
		}
		if top, err = gitTop(filepath.Dir(top)); err != nil {
			return false
		}
	}
	return false
}

// attendedIn finds the live conversations and Tasks of the projects whose folder is the one asked for, and names these.
func (e *Engine) attendedIn(asked func(dir string) bool) (here []string, conversations []store.Conversation, tasks []store.TaskSummary, err error) {
	conversations, tasks, err = e.Store.Attended(nil)
	known := map[string]bool{}
	apart := func(repo string) bool {
		in, ok := known[repo]
		if !ok {
			// One whose folder is gone lies nowhere.
			dir, err := fileio.ResolveLinks(repo)
			in = err == nil && asked(dir)
			if known[repo] = in; in {
				here = append(here, repo)
			}
		}
		return !in
	}
	conversations = slices.DeleteFunc(conversations, func(c store.Conversation) bool { return c.Side || apart(c.Folder) })
	tasks = slices.DeleteFunc(tasks, func(t store.TaskSummary) bool { return apart(t.Repo) })
	return here, conversations, tasks, err
}

// working tells whether a turn of a conversation goes on, also while it waits for an answer.
func (e *Engine) working(id string) bool {
	e.mu.Lock()
	l := e.active[id]
	e.mu.Unlock()
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.idle
}
