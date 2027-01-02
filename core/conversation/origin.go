package conversation

import (
	"context"
	"errors"
	"maps"
	"os/exec"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// place names where origin leads, or with "--push" where a push to it goes.
func (x projectIndex) place(ctx context.Context, how ...string) (string, error) {
	address, err := readProjectGit(ctx, x.top, nil, append(append([]string{"remote", "get-url"}, how...), "origin")...)
	return gitops.Place(strings.TrimSpace(string(address))), err
}

// ErrMoved says that origin leads elsewhere than the screen shows.
var ErrMoved = lang.Errorf("그사이 origin의 주소가 바뀌었습니다. 새로 읽은 것을 보고 다시 누르세요")

// SamePlace refuses what goes to origin once that leads elsewhere. A person presses for the place that the screen names, and
// a model is let do it for the one that it was decided on.
func SamePlace(shown, now string) error {
	if shown != now {
		return ErrMoved
	}
	return nil
}

// Origin tells how the branch of a folder stands at origin, as far as this computer knows.
type Origin struct {
	Place  string // as a person names it, such as github.com/almond-lab/demo-kit; empty without an origin
	Branch string // the one in use here, empty for a commit of none
	Commit string // the last one of the branch there, empty where it has no such branch
	known  map[string]string
	usual  string // the branch that work starts from there, empty when this computer does not know
}

// Named gives what this computer calls a branch at origin: what it knows of that, or else its own branch of that name.
func (o Origin) Named(branch string) string {
	if o.known[branch] != "" {
		return "origin/" + branch
	}
	return branch
}

// Of gives the last commit of a branch at origin, empty where it has no such branch.
func (o Origin) Of(branch string) string { return o.known[branch] }

// OriginPlace reads the destination without enumerating branches.
func OriginPlace(ctx context.Context, folder string) (string, error) {
	_, place, err := originOf(ctx, folder)
	return place, err
}

func originOf(ctx context.Context, folder string) (projectIndex, string, error) {
	index, err := indexOf(folder)
	if errors.Is(err, errNoRepository) {
		return index, "", nil
	}
	if err != nil {
		return index, "", err
	}
	place, err := index.place(ctx)
	if _, none := errors.AsType[*exec.ExitError](err); none {
		return index, "", ctx.Err()
	}
	return index, place, err
}

func AtOrigin(ctx context.Context, folder string) (Origin, error) {
	index, place, err := originOf(ctx, folder)
	if err != nil || place == "" {
		return Origin{}, err
	}
	o := Origin{Place: place, known: map[string]string{}}
	refs, err := readProjectGit(ctx, index.top, nil, "for-each-ref", "--format=%(HEAD)%(refname) %(objectname) %(symref)", "refs/heads", theirs)
	if err != nil {
		return o, err
	}
	for line := range strings.Lines(string(refs)) {
		ref, commit, _ := strings.Cut(strings.TrimSpace(line), " ")
		commit, head, _ := strings.Cut(commit, " ")
		if name, ok := strings.CutPrefix(ref, "*refs/heads/"); ok {
			o.Branch = name
		} else if ref == theirs+"HEAD" {
			o.usual = strings.TrimPrefix(head, theirs)
		} else if name, ok := strings.CutPrefix(ref, theirs); ok {
			o.known[name] = commit
		}
	}
	o.Commit = o.known[o.Branch]
	return o, nil
}

// PullStart is what a pull request of the branch of a folder can be made of.
type PullStart struct {
	Bases []string `json:"bases"`           // the branches of origin that it can go into
	Base  string   `json:"base,omitempty"`  // the one that the work started from, where this computer knows that
	Title string   `json:"title,omitempty"` // of the commit, when it is the only one
}

// PullStart gives nil when the branch has nothing that the one it started from has not.
func (e *Engine) PullStart(ctx context.Context, folder string, o Origin) (*PullStart, error) {
	made, err := e.Store.Worktrees()
	if err != nil {
		return nil, err
	}
	p := PullStart{Bases: slices.DeleteFunc(slices.Sorted(maps.Keys(o.known)), func(name string) bool { return name == o.Branch })}
	from := o.usual
	if i := slices.IndexFunc(made, func(w store.HeldWorktree) bool {
		return w.State != store.WorktreeCleared && fileio.NormalizedPath(w.Folder) == fileio.NormalizedPath(folder)
	}); i >= 0 && o.known[made[i].Origin] != "" {
		from = made[i].Origin
	}
	if o.Branch == "" || o.Branch == from || len(p.Bases) == 0 {
		return nil, nil
	}
	if o.known[from] == "" {
		return &p, nil
	}
	p.Base = from
	span := []string{theirs + from + "..HEAD"}
	if o.Commit == "" { // It has yet to be sent, with commits of its own.
		span = append(span, "--not", "--remotes=origin")
	}
	commits, err := lastCommits(ctx, folder, 2, span...)
	if err != nil || len(commits) == 0 {
		return nil, err
	}
	if len(commits) == 1 {
		p.Title = commits[0].Title
	}
	return &p, nil
}
