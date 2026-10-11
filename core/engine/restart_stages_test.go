package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type restartGate struct {
	mu      sync.Mutex
	calls   int
	blocked chan struct{}
	failAt  int
}

func (g *restartGate) Run(ctx context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	g.mu.Lock()
	g.calls++
	n := g.calls
	g.mu.Unlock()
	if n == 1 && g.blocked != nil {
		close(g.blocked)
		<-ctx.Done()
		return gate.Report{}, ctx.Err()
	}
	if n == g.failAt {
		return gate.Report{Passed: false}, nil
	}
	return CommandGate{}.Run(ctx, dir, commands, opts)
}

func restartFixture(t *testing.T, f *fixture, stopped <-chan error) {
	f.cancel()
	checkStopped(t, stopped)
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.e.continued[taskKey{"g1", "t1"}] == nil {
		t.Fatalf("not continued: %s", f.log.String())
	}
}

func TestE2ERestartRedoesGate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	g := &restartGate{blocked: make(chan struct{})}
	f.deps.Gate = g
	f.e = New(f.deps)
	stopped := make(chan error, 1)
	go func() { stopped <- f.e.Run(f.ctx) }()
	awaitSignal(t, g.blocked)
	first := runsAt(f.runs("t1"), "gate")[0]
	restartFixture(t, f, stopped)
	f.done()
	gates := runsAt(f.runs("t1"), "gate")
	if len(gates) != 2 || gates[0].Status != "interrupted" || gates[1].Status != "succeeded" || gates[1].CandidateCommit != first.CandidateCommit {
		t.Fatalf("gate not repeated on same candidate: %+v", gates)
	}
	if len(runsAt(f.runs("t1"), "prepare")) != 1 || len(runsAt(f.runs("t1"), "capture")) != 1 || f.provider.count("t1/implementer") != 1 {
		t.Fatal("restart redid implementation or capture")
	}
	if task := f.task("t1"); task.Status != graph.Done || task.Attempt != 1 || task.MergedCommit != first.CandidateCommit {
		t.Fatalf("task: %+v", task)
	}
}

type appliedGit struct {
	Git
	blocked chan struct{}
}

func (g *appliedGit) CasBranch(ctx context.Context, branch, next, old string) error {
	if err := g.Git.CasBranch(ctx, branch, next, old); err != nil {
		return err
	}
	close(g.blocked)
	<-ctx.Done()
	return ctx.Err()
}

func TestE2ERestartSkipsAppliedMerge(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	g := &appliedGit{Git: f.git, blocked: make(chan struct{})}
	f.deps.Git = g
	f.e = New(f.deps)
	stopped := make(chan error, 1)
	go func() { stopped <- f.e.Run(f.ctx) }()
	awaitSignal(t, g.blocked)
	candidate := runsAt(f.runs("t1"), "merge")[0].CandidateCommit
	f.cancel()
	checkStopped(t, stopped)
	// The integration ref can advance after application. The recorded commit
	// must be this current head, not the original candidate or merge result.
	f.gitCmd("checkout", "--detach", "goal/g1")
	f.write("after.txt", "after merge\n")
	f.gitCmd("add", "after.txt")
	f.gitCmd("commit", "-qm", "Advance integration")
	head := f.gitCmd("rev-parse", "HEAD")
	f.gitCmd("update-ref", "refs/heads/goal/g1", head)
	if head == candidate {
		t.Fatal("fixture did not advance")
	}
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	f.e = New(f.deps)
	f.done()
	task := f.task("t1")
	if task.Status != graph.Done || task.Attempt != 1 || task.MergedCommit != head {
		t.Fatalf("applied merge: %+v %s", task, f.log.String())
	}
	if len(runsAt(f.runs("t1"), "gate")) != 1 || f.provider.count("t1/reviewer") != 1 {
		t.Fatal("applied merge rechecked earlier stages")
	}
	merges := runsAt(f.runs("t1"), "merge")
	if len(merges) != 2 || merges[0].Status != "interrupted" || merges[1].Status != "succeeded" {
		t.Fatalf("merge runs: %+v", merges)
	}
	if f.gitCmd("rev-parse", "HEAD") != head {
		t.Fatal("applied merge changed head")
	}
}

func TestRestartGateFailureStartsFreshFix(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	g := &restartGate{blocked: make(chan struct{}), failAt: 2}
	f.deps.Gate = g
	f.e = New(f.deps)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "first\n"), nil
		}
		text := req.Items[len(req.Items)-1].Text
		if !strings.HasPrefix(text, "# Round 2") || strings.Contains(text, "# Restart") || len(req.Items) < 3 {
			t.Errorf("fix conversation: %+v", req.Items)
		}
		return writeSubmit("t1.txt", "fixed\n"), nil
	})
	stopped := make(chan error, 1)
	go func() { stopped <- f.e.Run(f.ctx) }()
	awaitSignal(t, g.blocked)
	restartFixture(t, f, stopped)
	a := f.e.continued[taskKey{"g1", "t1"}]
	if a.spentTokens != 0 || a.spentDuration != 0 {
		t.Fatal("stage budget carried")
	}
	f.done()
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 2 || runs[1].Round != 2 || strings.Contains(runs[1].Result, "continued_from") {
		t.Fatalf("fix run: %+v", runs)
	}
}

func seedSubmittedAttempt(t *testing.T, f *fixture) *attemptState {
	_, a := seedRestartAttempt(t, f)
	a.submit = &agent.Submit{Summary: "First implementation", TestsRun: []string{"fixture"}}
	a.stage, a.result = "implement", a.submit
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.worktree, "t1.txt"), []byte("first\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return a
}

func startStageRow(t *testing.T, f *fixture, a *attemptState, stage string) int64 {
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: a.round, Stage: stage, Worktree: a.worktree, BaseCommit: a.base, CandidateCommit: a.candidate, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRestartAfterAdoptedCaptureGoesDirectlyToGate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	a := seedSubmittedAttempt(t, f)
	startStageRow(t, f, a, "capture")
	candidate, err := f.git.Capture(f.ctx, a.worktree, gitops.Message{Summary: a.submit.Summary, Task: "g1/t1", Attempt: 1, Round: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	next := f.e.continued[taskKey{"g1", "t1"}]
	if next == nil || next.capturedHead != candidate {
		t.Fatalf("capture not adopted: %+v", next)
	}
	if err := f.e.stage(f.ctx, next, "capture", func() error { return f.e.capture(f.ctx, next) }); err != nil {
		t.Fatal(err)
	}
	// Interrupt again between the adopted result and the gate opening.
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	next = f.e.continued[taskKey{"g1", "t1"}]
	if next == nil || next.entry != "gate" {
		t.Fatalf("completed capture repeated: %+v %s", next, f.log.String())
	}
	f.done()
	if f.task("t1").Attempt != 1 || f.task("t1").MergedCommit != candidate || len(runsAt(f.runs("t1"), "capture")) != 2 {
		t.Fatal("second restart repeated completed capture")
	}
}

func TestRestartCaptureUsesWorktreeHead(t *testing.T) {
	t.Parallel()
	for _, committed := range []bool{false, true} {
		t.Run(map[bool]string{false: "before commit", true: "after commit"}[committed], func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, oneTask(), nil)
			a := seedSubmittedAttempt(t, f)
			startStageRow(t, f, a, "capture")
			candidate := ""
			if committed {
				var err error
				candidate, err = f.git.Capture(f.ctx, a.worktree, gitops.Message{Summary: a.submit.Summary, Task: "g1/t1", Attempt: 1, Round: 1})
				if err != nil {
					t.Fatal(err)
				}
			}
			f.e = New(f.deps)
			f.done()
			task := f.task("t1")
			if task.Attempt != 1 || len(runsAt(f.runs("t1"), "prepare")) != 1 || f.provider.count("t1/implementer") != 0 {
				t.Fatalf("capture restarted: %+v %s", task, f.log.String())
			}
			if committed && task.MergedCommit != candidate {
				t.Fatalf("HEAD was not adopted: %+v", task)
			}
			if len(runsAt(f.runs("t1"), "gate")) != 1 {
				t.Fatal("capture did not go to gate")
			}
		})
	}
}

func (g appliedGit) GitRepo() *gitops.Repo { return repoFromGit(g.Git) }
