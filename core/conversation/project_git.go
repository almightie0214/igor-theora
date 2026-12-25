package conversation

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

// ProjectGit is what the Git of a project tells: the branch in use, the others, the latest commits
// and how many files are not committed. A folder that is in no repository has none of it.
type ProjectGit struct {
	Branch string `json:"branch"`
	// Commit is the short name of the last one, empty before the first.
	Commit   string   `json:"commit"`
	Branches []string `json:"branches"`
	Remotes  []string `json:"remotes"` // such as origin/main
	// Origin is the place that they are received from, such as github.com/almond-lab/demo-kit. Only with branches of it.
	Origin string `json:"origin,omitempty"`
	// Base is the branch that work usually starts from, empty when that is not known.
	Base    string   `json:"base,omitempty"`
	Commits []Commit `json:"commits"`
	Work    int      `json:"work"`   // files that are not committed
	Staged  int      `json:"staged"` // of these, the ones with something staged
	// Busy is what a model works on in the repository. Its branch stays as long as there is some.
	Busy []AtWork `json:"busy,omitempty"`
	// Elsewhere are the branches that other checkouts of the repository are on. Git lets no other folder have those.
	Elsewhere []BranchElsewhere `json:"elsewhere,omitempty"`
	// Cleared are the branches of the worktrees that were cleared.
	Cleared []BranchElsewhere `json:"cleared,omitempty"`
	// Ahead counts the commits since the worktree of a conversation began.
	Ahead int `json:"ahead,omitzero"`
}

// BranchElsewhere is a branch that another folder is on, with the conversation that the folder is a worktree of, if any.
type BranchElsewhere struct {
	Branch string `json:"branch"`
	Folder string `json:"folder"`
	AtWork
}

type Commit struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	At    string `json:"at"`
}

// ProjectGit reads it anew each time: whoever works in the folder changes it.
func (e *Engine) ProjectGit(ctx context.Context, repo string) (ProjectGit, error) {
	out := ProjectGit{Branches: []string{}, Remotes: []string{}, Commits: []Commit{}}
	dir, err := fileio.ResolveLinks(repo)
	if err != nil {
		return out, err
	}
	index, err := openIndex(dir)
	if errors.Is(err, errNoRepository) {
		return out, nil
	}
	if err == nil {
		_, out.Busy, err = e.inRepository(index)
	}
	if err != nil {
		return out, err
	}
	status, err := readProjectGit(ctx, dir, nil, "status", "--porcelain=v2", "--branch", "-z", "--no-renames", "--untracked-files=all", "--ignore-submodules=dirty", "--", ".")
	if err != nil {
		return out, err
	}
	for line := range strings.SplitSeq(string(status), "\x00") {
		out.count(line)
	}
	refs, err := readProjectGit(ctx, dir, nil, "for-each-ref", "--format=%(refname)%00%(symref)", "--sort=-committerdate", "refs/heads", "refs/remotes")
	if err != nil {
		return out, err
	}
	for line := range strings.Lines(string(refs)) {
		out.name(strings.TrimSuffix(line, "\n"))
	}
	if err := out.from(ctx, index); err != nil {
		return out, err
	}
	if err := e.otherCheckouts(ctx, index.top, &out); err != nil {
		return out, err
	}
	if out.Base == "" {
		if i := slices.IndexFunc(out.Branches, func(name string) bool { return name == "main" || name == "master" }); i >= 0 {
			out.Base = out.Branches[i]
		}
	}
	if out.Commit == "" {
		return out, nil
	}
	out.Commits, err = lastCommits(ctx, dir, 30)
	return out, err
}

// from reads where the branches of origin come from. They stay when the person takes origin away.
func (g *ProjectGit) from(ctx context.Context, x projectIndex) (err error) {
	if !slices.ContainsFunc(g.Remotes, func(name string) bool { return strings.HasPrefix(name, "origin/") }) {
		return nil
	}
	g.Origin, err = x.place(ctx)
	if _, none := errors.AsType[*exec.ExitError](err); none {
		return ctx.Err()
	}
	return err
}

// otherCheckouts reads what the other folders of the repository are on, and where the worktree of a conversation began.
func (e *Engine) otherCheckouts(ctx context.Context, top string, out *ProjectGit) error {
	list, err := gitops.Checkouts(ctx, top)
	if err != nil {
		return err
	}
	made, err := e.Store.Worktrees()
	if err != nil {
		return err
	}
	for _, w := range made {
		if w.State == store.WorktreeCleared && !w.Side {
			out.Cleared = append(out.Cleared, BranchElsewhere{w.Branch, w.Folder, AtWork{w.ID, w.Title}})
		}
	}
	for _, c := range list {
		i := slices.IndexFunc(made, func(w store.HeldWorktree) bool {
			return fileio.NormalizedPath(w.Folder) == fileio.NormalizedPath(c.Folder)
		})
		if !sameDirectory(c.Folder, top) {
			if name, ok := strings.CutPrefix(c.Branch, "refs/heads/"); ok {
				at := BranchElsewhere{Branch: name, Folder: c.Folder}
				if i >= 0 {
					at.AtWork = AtWork{made[i].ID, made[i].Title}
				}
				out.Elsewhere = append(out.Elsewhere, at)
			}
		} else if i >= 0 {
			if from := made[i].Origin; slices.Contains(out.Branches, from) || slices.Contains(out.Remotes, from) {
				out.Base = from
			}
			count, err := readProjectGit(ctx, top, nil, "rev-list", "--count", made[i].Base+"..HEAD")
			if err != nil {
				return err
			}
			if out.Ahead, err = strconv.Atoi(strings.TrimSpace(string(count))); err != nil {
				return err
			}
		}
	}
	return nil
}

// lastCommits reads the latest of a span, or those that lead to the last one.
func lastCommits(ctx context.Context, dir string, most int, span ...string) ([]Commit, error) {
	log, err := readProjectGit(ctx, dir, nil, append([]string{"log", "-z", "--max-count=" + strconv.Itoa(most), "--no-show-signature", commitLines}, span...)...)
	return readCommits(log), err
}

// commitLines has git log -z print what readCommits reads.
const commitLines = "--format=%h%n%cI%n%s"

func readCommits(log []byte) []Commit {
	list := []Commit{}
	for entry := range strings.SplitSeq(string(log), "\x00") {
		if parts := strings.SplitN(strings.TrimSpace(entry), "\n", 3); len(parts) == 3 {
			list = append(list, Commit{ID: parts[0], At: parts[1], Title: parts[2]})
		} else if len(parts) == 2 {
			list = append(list, Commit{ID: parts[0], At: parts[1]})
		}
	}
	return list
}

// count reads one entry of git status: something about the branch, or a file that is not committed.
func (g *ProjectGit) count(line string) {
	switch {
	case strings.HasPrefix(line, "# branch.oid "):
		if id := strings.TrimPrefix(line, "# branch.oid "); id != "(initial)" {
			g.Commit = id[:12]
		}
	case strings.HasPrefix(line, "# branch.head "):
		if g.Branch = strings.TrimPrefix(line, "# branch.head "); g.Branch == "(detached)" {
			g.Branch = g.Commit
		}
	case len(line) > 3 && strings.ContainsAny(line[:1], "12u?"):
		g.Work++
		// Of the two letters the first is what is staged.
		if line[0] != '?' && line[2] != '.' {
			g.Staged++
		}
	}
}

// name reads a branch, and where the head of a remote stands: at the one its work starts from.
func (g *ProjectGit) name(line string) {
	ref, head, _ := strings.Cut(line, "\x00")
	if head != "" {
		if base, ok := strings.CutPrefix(head, "refs/remotes/"); ok && (g.Base == "" || strings.HasPrefix(ref, "refs/remotes/origin/")) {
			g.Base = base
		}
	} else if name, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
		g.Branches = append(g.Branches, name)
	} else if name, ok := strings.CutPrefix(ref, "refs/remotes/"); ok {
		g.Remotes = append(g.Remotes, name)
	}
}
