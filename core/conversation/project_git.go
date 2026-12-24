package conversation

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// ProjectGit is what the Git of a project tells: the branch in use, the others, the latest commits
// and how many files are not committed. A folder that is in no repository has none of it.
type ProjectGit struct {
	Branch string `json:"branch"`
	// Commit is the short name of the last one, empty before the first.
	Commit   string   `json:"commit"`
	Branches []string `json:"branches"`
	Remotes  []string `json:"remotes"` // such as origin/main
	// Base is the branch that work usually starts from, empty when that is not known.
	Base    string   `json:"base,omitempty"`
	Commits []Commit `json:"commits"`
	Work    int      `json:"work"`   // files that are not committed
	Staged  int      `json:"staged"` // of these, the ones with something staged
	// Busy is what a model works on in the repository. Its branch stays as long as there is some.
	Busy []AtWork `json:"busy,omitempty"`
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
	if out.Base == "" {
		if i := slices.IndexFunc(out.Branches, func(name string) bool { return name == "main" || name == "master" }); i >= 0 {
			out.Base = out.Branches[i]
		}
	}
	if out.Commit == "" {
		return out, nil
	}
	out.Commits, err = lastCommits(ctx, dir)
	return out, err
}

func lastCommits(ctx context.Context, dir string) ([]Commit, error) {
	list := []Commit{}
	log, err := readProjectGit(ctx, dir, nil, "log", "-z", "--max-count=30", "--no-show-signature", "--format=%h%n%cI%n%s")
	for entry := range strings.SplitSeq(string(log), "\x00") {
		if parts := strings.SplitN(strings.TrimSpace(entry), "\n", 3); len(parts) == 3 {
			list = append(list, Commit{ID: parts[0], At: parts[1], Title: parts[2]})
		} else if len(parts) == 2 {
			list = append(list, Commit{ID: parts[0], At: parts[1]})
		}
	}
	return list, err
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
