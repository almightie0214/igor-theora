package engine

import (
	"context"
	"sync/atomic"

	"github.com/almightie0214/igor-theora/core/gitops"
)

type taskSequencerGit struct {
	Git
	active atomic.Bool
	reads  atomic.Int32
	first  bool
}

func (g *taskSequencerGit) TaskState(ctx context.Context, path, branch string) (gitops.TaskState, error) {
	state, err := g.Git.TaskState(ctx, path, branch)
	if err == nil && g.active.Load() && (!g.first || g.reads.Add(1) <= 1) {
		state.Operations = append(state.Operations, "sequencer=0123456789abcdef")
	}
	return state, err
}
