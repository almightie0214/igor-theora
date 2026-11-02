package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

type taskStateFailureGit struct {
	Git
	fail atomic.Bool
}

func (g *taskStateFailureGit) TaskState(ctx context.Context, path, branch string) (gitops.TaskState, error) {
	if g.fail.Load() {
		return gitops.TaskState{}, errors.New("task state read failed")
	}
	return g.Git.TaskState(ctx, path, branch)
}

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

func checkTaskSequencer(t *testing.T, interrupted bool) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	g := &taskSequencerGit{Git: f.git}
	f.e.deps.Git = g
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	head := f.treeHead(a.worktree)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		if err := os.WriteFile(filepath.Join(a.worktree, "t1.txt"), []byte("local work\n"), 0600); err != nil {
			t.Fatal(err)
		}
		g.active.Store(true)
		if interrupted {
			cancel()
			return codex.Response{}, context.Canceled
		}
		return response(laneTerminal("submit")), nil
	})
	err := f.e.implement(ctx, a)
	if interrupted {
		if failure(err) != graph.Interrupted {
			t.Fatal("interruption not recorded", err)
		}
		if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
			t.Fatal(err)
		}
		f.e = New(f.e.deps)
		if next, err := f.e.resume(f.ctx, a.task); err == nil {
			t.Fatal("sequencer change accepted after restart", next)
		}
	} else if err == nil || !a.gitChanged {
		t.Fatal("sequencer change accepted at submit", err)
	}
	assertTaskGitUntouched(t, f, a.worktree, a.branch, head, "sequencer")
	if f.branchHead(a.branch) != head || len(f.calls("RemoveWorktree")) != 0 {
		t.Fatal("sequencer tree changed or removed")
	}
}
