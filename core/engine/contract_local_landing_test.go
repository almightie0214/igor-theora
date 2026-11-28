package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing/synctest"
)

func caseLocalModeDirtyCheckoutDelaysAdvance(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseLocalModeDirtyCheckoutDelaysAdvance)
}

func bubblecaseLocalModeDirtyCheckoutDelaysAdvance(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	g := localAdvanceGit{Git: f.git, dirty: true}
	f.e.deps.Git = &g
	f.done()
	task := f.task("T-1")
	if task.Status != graph.Done || f.remoteHead() != task.MergedCommit || f.head() != f.base {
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
	synctest.Test(t, bubblecaseLocalMainAncestryRetry)
}

func bubblecaseLocalMainAncestryRetry(t *testing.T) {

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

func caseLocalMainRepeatTick(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseLocalMainRepeatTick)
}

// §16 반복 판정: local main already equals the tracking head, so later ticks run no git judgment.
func bubblecaseLocalMainRepeatTick(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.e.startAfter = f.clock.Now().Add(time.Hour)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	next := f.commit(map[string]string{"docs/change.md": "documentation\n"})
	f.resetHead(f.base)
	f.moveMain(next)
	f.tick()
	if f.head() != next || len(f.calls("AdvanceBranch")) != 1 {
		t.Fatalf("fixture did not advance local main: %s", f.log.String())
	}
	judged := len(f.calls("IsAncestor"))
	if judged != 1 {
		t.Fatalf("fixture did not run the local main judgment: %d ancestry calls", judged)
	}
	for range 2 {
		f.clock.advance(time.Minute)
		f.e.Wake()
		f.tick()
	}
	if got := len(f.calls("IsAncestor")); got != judged || len(f.calls("AdvanceBranch")) != 1 {
		t.Fatalf("unchanged head repeated the local main judgment: ancestry %d -> %d, advance %d; %s", judged, got, len(f.calls("AdvanceBranch")), f.log.String())
	}
}
