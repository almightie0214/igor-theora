package snapshot

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
)

// Moves is what going back to a saved turn changes in the project's Git, besides the files.
type Moves struct {
	// Moved tells that a branch, a tag or what is checked out is another one.
	Moved bool     `json:"moved,omitzero"`
	Lost  Commits  `json:"lost"`           // no branch leads to them after it
	Back  Commits  `json:"back"`           // none leads to them now
	Gone  []string `json:"gone,omitempty"` // branches and tags that were not there
}

// Commits are the newest of some, and how many there are.
type Commits struct {
	List  []Commit `json:"list,omitempty"`
	Count int      `json:"count,omitzero"`
}

// Commit is one of them. Remote tells that a remote has it.
type Commit struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Remote bool   `json:"remote,omitzero"`
}

const listedCommits = 20

// pointers is what the refs of a repository name, with the commit and the branch that is checked out.
type pointers struct {
	refs         map[string]string
	head, branch string
}

func (p pointers) commits() []string {
	return append(slices.Collect(maps.Values(p.refs)), p.head)
}

// TurnMoves tells what RestoreTurn would change in the project's Git.
func (r *Repo) TurnMoves(ctx context.Context, name string, t Turn) (m Moves, err error) {
	if t.GitDir == "" {
		return m, nil
	}
	store, err := r.refStore(ctx, t.Format)
	if err != nil {
		return m, err
	}
	now, then, err := r.pointers(ctx, store, name, t)
	if err != nil {
		return m, err
	}
	if now.head == then.head && now.branch == then.branch && maps.Equal(now.refs, then.refs) {
		return m, nil
	}
	m.Moved = true
	for _, ref := range slices.Sorted(maps.Keys(now.refs)) {
		kind, short, _ := strings.Cut(ref, "/")
		if _, stays := then.refs[ref]; !stays && (kind == "heads" || kind == "tags") {
			m.Gone = append(m.Gone, short)
		}
	}
	if m.Lost, err = r.between(ctx, store, now.commits(), then.commits()); err != nil {
		return m, err
	}
	m.Back, err = r.between(ctx, store, then.commits(), now.commits())
	return m, err
}

// pointers reads those of the project and of a saved turn, but of the refs that a restore leaves.
func (r *Repo) pointers(ctx context.Context, store *Repo, name string, t Turn) (now, then pointers, err error) {
	spared, err := r.spared(ctx, store, name, t)
	if err != nil {
		return now, then, err
	}
	now.refs, err = refsOf(spared)(readWorktreeGit(ctx, r.work, nil, "for-each-ref", "--format=%(objectname) %(refname:lstrip=1)"))
	if err != nil {
		return now, then, err
	}
	then.refs, err = refsOf(spared)(store.output(ctx, "for-each-ref", "--format=%(objectname) %(refname:lstrip=3)", "refs/turns/"+name+"/"))
	if err != nil {
		return now, then, err
	}
	then.head, then.branch = t.Head, t.Branch
	now.head, now.branch, err = r.checkedOut(ctx, t)
	return now, then, err
}

// refsOf reads what each ref names, but of those that a restore leaves.
func refsOf(spared []string) func([]byte, error) (map[string]string, error) {
	return func(out []byte, err error) (map[string]string, error) {
		refs := map[string]string{}
		for line := range strings.Lines(string(out)) {
			id, ref, _ := strings.Cut(strings.TrimSpace(line), " ")
			if !slices.Contains(spared, ref) && !strings.HasPrefix(ref, "remotes/") {
				refs[ref] = id
			}
		}
		return refs, err
	}
}

// checkedOut tells the commit and the branch that the project is on, each empty when there is none.
func (r *Repo) checkedOut(ctx context.Context, t Turn) (commit, branch string, err error) {
	head, err := readWorktreeGit(ctx, r.work, nil, "rev-parse", "--verify", "--quiet", "HEAD")
	if err != nil && !isMissingRef(err) {
		return "", "", err
	}
	branch, err = headBranch(t.GitDir)
	return strings.TrimSpace(string(head)), branch, err
}

// between finds the commits that lead to some tips and not to others. Those of a saved turn may be in the store alone.
func (r *Repo) between(ctx context.Context, store *Repo, from, without []string) (found Commits, err error) {
	var tips bytes.Buffer
	some := false
	for _, id := range from {
		if id != "" {
			some = true
			tips.WriteString(id + "\n")
		}
	}
	if !some {
		return found, nil
	}
	for _, id := range without {
		if id != "" {
			tips.WriteString("^" + id + "\n")
		}
	}
	log := func(args ...string) ([]string, error) {
		cmd, err := gitops.ProjectCommand(ctx, r.work, append([]string{"--no-optional-locks", "log", "--no-show-signature", "--stdin"}, args...)...)
		if err != nil {
			return nil, err
		}
		cmd.Stdin = bytes.NewReader(tips.Bytes())
		cmd.Env = append(cmd.Env, `GIT_ALTERNATE_OBJECT_DIRECTORIES="`+filepath.ToSlash(filepath.Join(store.dir, "objects"))+`"`)
		out, err := cmd.Output()
		if e, ok := errors.AsType[*exec.ExitError](err); ok {
			err = gitops.CommandError(args, err, e.Stderr)
		}
		return slices.Collect(strings.Lines(string(out))), err
	}
	all, err := log("--format=%H %s")
	if found.Count = len(all); err != nil || found.Count == 0 {
		return found, err
	}
	alone, err := log("--format=%H", "--not", "--remotes")
	for _, line := range all[:min(len(all), listedCommits)] {
		id, title, _ := strings.Cut(strings.TrimSpace(line), " ")
		found.List = append(found.List, Commit{ID: id, Title: title, Remote: !slices.Contains(alone, id+"\n")})
	}
	return found, err
}
