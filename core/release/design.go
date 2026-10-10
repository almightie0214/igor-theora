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

// The card and the gated tree must describe the same design, including updates
// accepted after candidate selection or while gate/review was running. Landing
// also compares the original card bytes atomically after push. Git's CRLF/LF
// text representation is equivalent here, but never changes the Store snapshot.
func (rn *Runner) designInput(ctx context.Context, r *Run, design string) error {
	data, err := rn.Git.FileAt(ctx, r.Candidate, "docs/design/"+r.Task.GoalID+".md")
	if err != nil && !errors.Is(err, gitops.ErrFileNotFound) {
		return gitFailure(err)
	}
	if strings.ReplaceAll(string(data), "\r\n", "\n") != strings.ReplaceAll(design, "\r\n", "\n") {
		return designChanged()
	}
	r.Result.Design = design
	return nil
}
