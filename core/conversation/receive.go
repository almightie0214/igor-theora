package conversation

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Others is where a branch here and the one at origin go apart.
type Others struct {
	Here    int      `json:"here"`    // commits that only this computer has
	Count   int      `json:"count"`   // and only origin
	Commit  string   `json:"commit"`  // the last one there
	Commits []Commit `json:"commits"` // the latest of those that only origin has
}

// others counts it by what this computer knows of origin.
func (x projectIndex) others(ctx context.Context, branch string) (*Others, error) {
	there := theirs + branch
	counts, err := readProjectGit(ctx, x.top, nil, "rev-list", "--left-right", "--count", "HEAD..."+there)
	if err != nil {
		return nil, err
	}
	var o Others
	here, count, _ := strings.Cut(strings.TrimSpace(string(counts)), "\t")
	if o.Here, err = strconv.Atoi(here); err != nil {
		return nil, err
	}
	if o.Count, err = strconv.Atoi(count); err != nil || o.Count == 0 {
		return &o, err
	}
	if o.Commit, err = commitID(ctx, x.top, there); err != nil {
		return nil, err
	}
	o.Commits, err = lastCommits(ctx, x.top, 3, "HEAD.."+there)
	return &o, err
}

// quietly keeps Git from tidying up behind it, which would be cut short with all that it leaves behind.
var quietly = []string{"-c", "gc.auto=0", "-c", "maintenance.auto=false"}

// fetch reads what origin has on a branch, or on all of them for *, when it is still at the place that was let. It changes no
// files. What this computer knows of other branches stays, also of those that origin has no more: it may be the last that
// names the commits of a worktree that was cleared.
func (x projectIndex) fetch(ctx context.Context, w *gitWork, place, branch string) error {
	now, err := x.place(ctx)
	if err == nil {
		err = SamePlace(place, now)
	}
	if err != nil {
		return err
	}
	cmd, err := gitops.ProjectCommand(ctx, x.top, slices.Concat(quietly, []string{"fetch", "--no-prune", "--no-recurse-submodules", "--refmap=", "origin", "+refs/heads/" + branch + ":" + theirs + branch})...)
	if err != nil {
		return err
	}
	return w.run(ctx, cmd)
}

// Received is how a branch was brought to where it is at origin.
type Received struct {
	Count   int      `json:"count"`          // of the commits
	Busy    []AtWork `json:"busy,omitempty"` // who works in the folder, so that nothing was done
	Refused *Refusal `json:"refused,omitempty"`
}

// ReceiveWish asks to take what the place that the screen shows has on the branch of a folder.
type ReceiveWish struct {
	Repo   string `json:"repo"`
	Place  string `json:"place"`
	Branch string `json:"branch"`
}

// Receive moves the branch of a folder forward to where it is at origin. It never merges, and writes over no file that is
// not committed.
func (e *Engine) Receive(ctx context.Context, wish ReceiveWish) (Received, error) {
	index, err := indexOf(wish.Repo)
	if err != nil {
		return Received{}, err
	}
	var end Received
	err = e.carryOut(ctx, index, wish.Repo, receiving, func(life context.Context, w *gitWork) (_ gitFailure, err error) {
		end, err = e.receive(life, index, w, wish)
		return gitFailure{}, err
	})
	if err != nil {
		return Received{}, err
	}
	return end, nil
}

func (e *Engine) receive(ctx context.Context, x projectIndex, w *gitWork, wish ReceiveWish) (Received, error) {
	branch := wish.Branch
	// ready tells who works in the folder, and refuses when the branch is not the one that the person saw.
	ready := func() (here []string, busy []AtWork, err error) {
		s, err := x.stage(ctx)
		if err == nil && (s.detached || s.branch != branch) {
			err = ErrStale
		}
		if err != nil {
			return nil, nil, err
		}
		return e.inRepository(x)
	}
	if _, busy, err := ready(); err != nil || len(busy) > 0 {
		return Received{Busy: busy}, err
	}
	if err := x.fetch(ctx, w, wish.Place, branch); errors.Is(err, ErrMoved) {
		return Received{}, err
	} else if err != nil {
		return Received{Refused: e.unfetched(wish.Place, w.said(), err)}, ctx.Err()
	}
	e.projects.Lock() // Only now, for it holds the Git of all projects.
	defer e.projects.Unlock()
	here, busy, err := ready()
	if err != nil || len(busy) > 0 {
		return Received{Busy: busy}, err
	}
	o, err := x.others(ctx, branch)
	switch {
	case err != nil || o.Count == 0:
		return Received{}, err
	case o.Here > 0:
		return Received{Refused: &Refusal{Why: "split", Others: o}}, nil
	}
	if refused := e.forward(ctx, x, w, branch); refused != nil {
		return Received{Refused: refused}, nil
	}
	for _, project := range here {
		e.FilesChanged(project)
	}
	return Received{Count: o.Count}, nil
}

// forward puts the branch on the commit that it has at origin, and its files. A merge of the person's settings may do
// otherwise: keep the branch and only stage it all (--squash), write over a file that Git ignores, or put away what is not
// committed and bring it back unstaged. Half a checkout would be left if it ended with the console.
func (e *Engine) forward(ctx context.Context, x projectIndex, w *gitWork, branch string) *Refusal {
	ctx = context.WithoutCancel(ctx)
	cmd, err := gitops.ProjectCommand(ctx, x.top, slices.Concat(quietly, []string{"merge", "--ff-only", "--no-squash", "--no-overwrite-ignore", "--no-autostash", theirs + branch})...)
	if err != nil {
		return &Refusal{Said: e.language().Error(err)}
	}
	err = w.run(ctx, cmd)
	if err == nil {
		return nil
	}
	said := w.said()
	var covered []string
	for line := range strings.SplitSeq(said, "\n") {
		if name, ok := strings.CutPrefix(line, "\t"); ok { // So Git lists the files that it would write over.
			covered = append(covered, name)
		}
	}
	if len(covered) > 0 {
		return &Refusal{Why: "covered", Said: strings.Join(covered, "\n")}
	}
	return &Refusal{Said: strings.TrimSpace(said + "\n\n" + e.language().Error(lang.Errorf("원격에서 받지 못했습니다: %w", err)))}
}

// unfetched reads why Git could not read origin.
func (e *Engine) unfetched(place, said string, err error) *Refusal {
	for line := range strings.SplitSeq(said, "\n") {
		if needsLogin(line) {
			return &Refusal{Why: "login", Said: line, Place: place}
		}
	}
	if said == "" {
		said = e.language().Error(err)
	}
	return &Refusal{Said: said}
}
