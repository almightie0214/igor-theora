package engine

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

// Hold a boundary while still delegating every operation to real Git.
type tellBoundaryGit struct {
	Git
	at               string
	mu               sync.Mutex
	paused           bool
	entered, release chan struct{}
}

func (g *tellBoundaryGit) pause(ctx context.Context, at string) {
	if g.at != at {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.paused {
		return
	}
	g.paused = true
	close(g.entered)
	select {
	case <-g.release:
	case <-ctx.Done():
	}
}

func (g *tellBoundaryGit) RemoteHead(ctx context.Context, remote, branch string) (string, error) {
	g.pause(ctx, "head")
	return g.Git.RemoteHead(ctx, remote, branch)
}

func (g *tellBoundaryGit) AddWorktree(ctx context.Context, path, branch, base string) error {
	g.pause(ctx, "worktree")
	return g.Git.AddWorktree(ctx, path, branch, base)
}

func TestTellDuringMaestroAdmissionIsInPacket(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	blockForMaestro(f, "t1")
	r := graph.TaskRef{GoalID: "g1", ID: "t1"}
	if err := f.db.Tell(f.ctx, r, "First message", "human"); err != nil {
		t.Fatal(err)
	}
	g := &tellBoundaryGit{Git: f.git, at: "head", entered: make(chan struct{}), release: make(chan struct{})}
	f.deps.Git = g
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "# Operator messages", "First message", "Concurrent message")
		return response(toolCall("reply", map[string]any{"text": "Both messages answered"})), nil
	})
	started := make(chan error, 1)
	go func() { started <- f.e.startMaestro(f.ctx) }()
	awaitSignal(t, g.entered)
	// In the old ordering this is after packet construction, before StartRun.
	if err := f.db.Tell(f.ctx, r, "Concurrent message", "human"); err != nil {
		t.Fatal(err)
	}
	close(g.release)
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	f.waitJobs()
	f.tick()
	runs := runsAt(f.runs("t1"), "maestro")
	if len(runs) != 1 || runs[0].Status != "succeeded" {
		t.Fatalf("runs: %+v", runs)
	}
	for i := 0; i < 3; i++ {
		f.tick()
	}
	if f.provider.count("t1/maestro") != 1 {
		t.Fatal("included message retriggered")
	}
}

func TestTellAfterMaestroSnapshotGetsNextPacket(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	blockForMaestro(f, "t1")
	r := graph.TaskRef{GoalID: "g1", ID: "t1"}
	if err := f.db.Tell(f.ctx, r, "First message", "human"); err != nil {
		t.Fatal(err)
	}
	g := &tellBoundaryGit{Git: f.git, at: "worktree", entered: make(chan struct{}), release: make(chan struct{})}
	f.deps.Git = g
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		packet := req.Items[0].Text
		if n == 0 && strings.Contains(packet, "Concurrent message") {
			t.Error("message arrived after snapshot")
		}
		if n == 1 {
			requireText(t, packet, "Reason for this run:", "Concurrent message")
		}
		return response(toolCall("reply", map[string]any{"text": "Answer"})), nil
	})
	if err := f.e.startMaestro(f.ctx); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, g.entered)
	if err := f.db.Tell(f.ctx, r, "Concurrent message", "human"); err != nil {
		t.Fatal(err)
	}
	close(g.release)
	f.until(func() bool {
		runs := runsAt(f.runs("t1"), "maestro")
		return len(runs) == 2 && runs[1].Status == "succeeded"
	})
	f.waitJobs()
	for i := 0; i < 3; i++ {
		f.tick()
	}
	if f.provider.count("t1/maestro") != 2 {
		t.Fatal("late message was lost or retriggered")
	}
}

func (g *tellBoundaryGit) GitRepo() *gitops.Repo { return repoFromGit(g.Git) }
