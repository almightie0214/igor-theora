package engine

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"

	"strings"
	"testing"
	"time"
)

func caseMergeLandsOnTheoraRefWithoutUpstream(t *testing.T) {
	t.Parallel()
	f := localFixture(t, oneTask())
	f.done()
	task := f.task("t1")
	if task.Status != graph.Done || task.MergedCommit != localHead(t, f) || f.head() != task.MergedCommit {
		t.Fatal(task, f.head())
	}
	if len(f.calls("PushCommit")) != 0 || len(f.calls("Fetch")) != 0 || f.e.state.PushFailed != nil {
		t.Fatal("local publication used remote")
	}
	run := runsAt(f.runs("t1"), "merge")[0]
	var result mergeResult
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil || result.ExpectedOld != f.base || result.New != task.MergedCommit || result.PushError != nil {
		t.Fatal(run, err)
	}
}

func caseLocalModeDirtyCheckoutDelaysAdvance(t *testing.T) {
	t.Parallel()
	f := localFixture(t, oneTask())
	g := localAdvanceGit{Git: f.git, dirty: true}
	f.e.deps.Git = &g
	f.done()
	task := f.task("t1")
	if task.Status != graph.Done || localHead(t, f) != task.MergedCommit || f.head() != f.base {
		t.Fatal(task)
	}
	if !strings.Contains(f.log.String(), "local main not advanced") {
		t.Fatal(f.log.String())
	}
	g.dirty = false
	f.clock.advance(time.Minute)
	f.tick()
	if f.head() != task.MergedCommit {
		t.Fatal("clean checkout did not advance")
	}
}

type localAdvanceGit struct {
	Git
	dirty       bool
	unchecked   bool
	ancestryErr error
}

func (g *localAdvanceGit) AdvanceBranch(ctx context.Context, branch, next, old string) (gitops.CommandResult, error) {
	if g.unchecked {
		return gitops.CommandResult{}, gitops.ErrBranchNotCheckedOut
	}
	if g.dirty {
		return gitops.CommandResult{}, errors.New("dirty checkout")
	}
	return g.Git.AdvanceBranch(ctx, branch, next, old)
}

func (g *localAdvanceGit) IsAncestor(ctx context.Context, from, to string) (bool, error) {
	forward, err := g.Git.IsAncestor(ctx, from, to)
	if g.ancestryErr != nil {
		return false, g.ancestryErr
	}
	return forward, err
}

func caseLocalMainAncestryRetry(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.startAfter = f.clock.Now().Add(time.Hour)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	next := f.commit(map[string]string{"docs/change.md": "documentation\n"})
	f.resetHead(f.base)
	f.moveMain(next)
	g := &localAdvanceGit{Git: f.git, ancestryErr: errors.New("git ancestry failed")}
	f.e.deps.Git = g
	f.tick()
	requireText(t, f.log.String(), `"level":"WARN","msg":"local main ancestry check failed","stage":"main","exit_code":-1`)
	if strings.Contains(f.log.String(), "not behind") || f.head() != f.base {
		t.Fatal("failed ancestry check was treated as a normal judgment", f.log.String())
	}
	calls, warnings := len(f.calls("IsAncestor")), strings.Count(f.log.String(), `"level":"WARN"`)
	if calls != 1 {
		t.Fatal("ancestry failure was not exercised", calls)
	}
	f.clock.advance(time.Minute - time.Nanosecond)
	f.e.Wake()
	f.tick()
	if len(f.calls("IsAncestor")) != calls || strings.Count(f.log.String(), `"level":"WARN"`) != warnings {
		t.Fatal("another wake repeated ancestry lookup or warning before one minute", f.log.String())
	}
	g.ancestryErr = nil
	f.clock.advance(time.Nanosecond)
	f.tick()
	if len(f.calls("IsAncestor")) != calls+1 || f.head() != next || len(f.calls("AdvanceBranch")) != 1 {
		t.Fatal("local main did not retry and advance after one minute", f.log.String())
	}
	if strings.Count(f.log.String(), `"level":"WARN"`) != warnings {
		t.Fatal("successful retry warned", f.log.String())
	}
}

func caseLocalModeDivergedMainWarns(t *testing.T) {
	t.Parallel()
	f := localFixture(t, oneTask())
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	engineHead := f.commit(map[string]string{"engine.txt": "engine\n"})
	f.resetHead(f.base)
	userHead := f.commit(map[string]string{"user.txt": "user\n"})
	if _, err := f.git.CasRef(f.ctx, "refs/theora/main", engineHead, f.base); err != nil {
		t.Fatal(err)
	}
	f.done()
	f.tick()
	f.tick()
	if got := f.e.state.LocalMainDiverged; got == nil || got.Local != userHead || got.Theora != localHead(t, f) {
		t.Fatal(got)
	}
	if got := readState(t, f).LocalMainDiverged; got == nil || got.Local != userHead || got.Theora != localHead(t, f) {
		t.Fatal("divergence missing from run.state", got)
	}
	if strings.Count(f.log.String(), `"msg":"local main diverged"`) != 1 {
		t.Fatal(f.log.String())
	}
	if f.head() != userHead || f.task("t1").Status != graph.Done {
		t.Fatal(f.task("t1"))
	}
	data := f.fileAt(localHead(t, f), "engine.txt")
	if data != "engine\n" {
		t.Fatal(data)
	}
	f.resetHead(localHead(t, f))
	f.tick()
	if f.e.state.LocalMainDiverged != nil || readState(t, f).LocalMainDiverged != nil {
		t.Fatal("divergence not cleared")
	}
}

func localFixture(t *testing.T, tasks []graph.Task) *fixture {
	f := newFixture(t, tasks, nil)
	g := f.git.(*fakeGit)
	g.state.mu.Lock()
	delete(g.state.tracking, "main")
	g.state.mu.Unlock()
	return f
}

func localHead(t *testing.T, f *fixture) string {
	head, err := f.git.RefHead(f.ctx, "refs/theora/main")
	if err != nil {
		t.Fatal(err)
	}
	return head
}
