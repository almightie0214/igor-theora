package conversation

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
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

// inRepository names the projects that lie in a repository, and what a model works on there.
func (e *Engine) inRepository(index projectIndex) (here []string, busy []AtWork, err error) {
	conversations, tasks, err := e.Store.Attended(nil)
	if err != nil {
		return nil, nil, err
	}
	known := map[string]bool{}
	inside := func(repo string) bool {
		in, ok := known[repo]
		if !ok {
			// One whose folder is gone lies nowhere.
			if dir, err := fileio.ResolveLinks(repo); err == nil {
				at, err := openIndex(dir)
				in = err == nil && at.repository() == index.repository()
			}
			if known[repo] = in; in {
				here = append(here, repo)
			}
		}
		return in
	}
	for _, c := range conversations {
		if inside(c.Repo) && e.working(c.ID) {
			busy = append(busy, AtWork{c.ID, c.Title})
		}
	}
	for _, t := range tasks {
		if inside(t.Repo) && (t.Display == "running" || t.Display == "landing") {
			busy = append(busy, AtWork{t.ID, t.Title})
		}
	}
	return here, busy, nil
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
