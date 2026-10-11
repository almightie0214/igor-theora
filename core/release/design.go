package release

import (
	"context"
	"errors"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

func designChanged() error {
	return &agent.RunError{Failure: string(graph.Interrupted), Cause: errors.New("Goal design changed during landing; validate the updated Goal head")}
}

// A supplied design must match the gated tree. An empty design only undoes this
// Goal's Design commits: validate the branch-point file (or its absence). Without
// such a commit, the card does not own the repository file. Landing also compares
// the original card bytes atomically after push; CRLF/LF is equivalent here.
func (rn *Runner) designInput(ctx context.Context, r *Run, design string) error {
	name := "docs/design/" + r.Task.GoalID + ".md"
	data, err := rn.Git.FileAt(ctx, r.Candidate, name)
	if err != nil && !errors.Is(err, gitops.ErrFileNotFound) {
		return gitFailure(err)
	}
	found := err == nil
	want, wantFound := []byte(design), true
	if design == "" {
		base, managed, err := rn.Git.GoalDesignBase(ctx, r.Task.GoalID, r.Candidate, r.Result.Main)
		if err != nil {
			return gitFailure(err)
		}
		if !managed {
			r.Result.Design = design
			return nil
		}
		want, err = rn.Git.FileAt(ctx, base, name)
		if err != nil && !errors.Is(err, gitops.ErrFileNotFound) {
			return gitFailure(err)
		}
		wantFound = err == nil
	}
	if found != wantFound || strings.ReplaceAll(string(data), "\r\n", "\n") != strings.ReplaceAll(string(want), "\r\n", "\n") {
		return designChanged()
	}
	r.Result.Design = design
	return nil
}
