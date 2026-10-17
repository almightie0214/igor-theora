package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Record actual Clock waits, including cancellation, rather than inferring a
// reservation from the retry timestamp. All engine progress below comes from Run.
type ownClock struct {
	*testClock
	started, active map[time.Time]int
}

func (c *ownClock) Wait(ctx context.Context, d time.Duration) error {
	c.mu.Lock()
	end := c.at.Add(d).UTC()
	c.waits++
	c.started[end]++
	c.active[end]++
	c.mu.Unlock()
	defer func() { c.mu.Lock(); c.active[end]--; c.mu.Unlock() }()
	for {
		c.mu.Lock()
		now, changed := c.at, c.changed
		c.mu.Unlock()
		if !now.Before(end) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}

func (c *ownClock) counts(at time.Time) (int, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.started[at.UTC()], c.active[at.UTC()]
}

type ownLoop struct {
	clock *ownClock
	ticks chan struct{}
	done  chan error
	ended bool
}

func startOwnRun(t *testing.T, f *fixture, before ...func()) *ownLoop {
	c := &ownClock{testClock: f.clock, started: map[time.Time]int{}, active: map[time.Time]int{}}
	r := &ownLoop{clock: c, ticks: make(chan struct{}, 64), done: make(chan error, 1)}
	f.deps = f.e.deps
	f.deps.Clock = c
	f.deps.Limits.TickInterval = 365 * 24 * time.Hour
	f.deps.AfterTick = func() {
		select {
		case r.ticks <- struct{}{}:
		default:
		}
	}
	f.e = New(f.deps)
	for _, setup := range before {
		setup()
	}
	go func() { r.done <- f.e.Run(f.ctx) }()
	t.Cleanup(func() {
		if !r.ended {
			r.stop(t, f)
		}
	})
	return r
}

func (r *ownLoop) finish(t *testing.T) error {
	r.ended = true
	select {
	case err := <-r.done:
		return err
	case <-time.After(30 * time.Second):
		t.Fatal("Run did not finish")
		return nil
	}
}

func (r *ownLoop) stop(t *testing.T, f *fixture) {
	f.cancel()
	if err := r.finish(t); !errors.Is(err, context.Canceled) {
		t.Errorf("Run: %v", err)
	}
}

func ownAwait(t *testing.T, f *fixture, check func() bool) {
	locked := func() bool {
		f.e.mu.Lock()
		defer f.e.mu.Unlock()
		return check()
	}
	if err := waitProgress(locked, f.progress, func() {}, nil, 30*time.Second, time.Minute); err != nil {
		t.Fatalf("Run made no progress: %v\n%s", err, f.log.String())
	}
}

func ownPulse(t *testing.T, f *fixture, r *ownLoop) {
	for len(r.ticks) > 0 {
		<-r.ticks
	}
	f.e.Wake()
	awaitSignal(t, r.ticks)
}

func ownTimer(t *testing.T, f *fixture, r *ownLoop, at time.Time) {
	ownAwait(t, f, func() bool { n, active := r.clock.counts(at); return n == 1 && active == 1 })
}

func TestCardRetryWakes(t *testing.T) {
	t.Parallel()
	f, base := newCardFixture(t)
	f.e.deps.Hosting = &cardFailHost{testHosting: base, fail: true}
	at := f.clock.Now().Add(5 * time.Minute)
	r := startOwnRun(t, f)
	ownAwait(t, f, func() bool {
		calls, _ := base.snapshot()
		return calls == "issue" && f.e.cardSync == nil
	})
	ownTimer(t, f, r, at) // worker and its context are already gone
	for range 3 {
		ownPulse(t, f, r)
	}
	f.clock.advance(5 * time.Minute)
	ownAwait(t, f, func() bool {
		calls, _ := base.snapshot()
		return calls == "issue,issue" && f.e.cardSync == nil
	})
	next := f.clock.Now().Add(5 * time.Minute)
	ownTimer(t, f, r, next)
	r.stop(t, f)
	ownAwait(t, f, func() bool { _, active := r.clock.counts(next); return active == 0 })
	f.clock.advance(5 * time.Minute)
	if calls, _ := base.snapshot(); calls != "issue,issue" {
		t.Fatal("stopped engine retried:", calls)
	}
}

func TestDesignPublishRetryWakes(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	updateDesign(t, f, "Publish this design\n")
	f.transition("t1", graph.Event{Kind: graph.Close, Reason: "only design publication"})
	f.failNext("PushCommit", errors.New("temporary push failure"))
	at := f.clock.Now().Add(time.Minute)
	r := startOwnRun(t, f)
	ownTimer(t, f, r, at)
	for range 4 {
		ownPulse(t, f, r)
	}
	f.clock.advance(time.Minute - time.Second)
	ownPulse(t, f, r)
	if got := len(f.calls("PushCommit")); got != 1 {
		t.Fatalf("publication retried early: %d", got)
	}
	if n, _ := r.clock.counts(at); n != 1 {
		t.Fatalf("duplicate reservation: %d", n)
	}
	f.clock.advance(time.Second)
	ownAwait(t, f, func() bool {
		goal, err := f.db.Goal(f.ctx, "g1")
		return err == nil && goal.DesignPublished == store.DesignHash(goal.Design)
	})
	if got := len(f.calls("PushCommit")); got != 2 {
		t.Fatalf("publication attempts: %d", got)
	}
	if f.fileAt(f.remoteHead(), "docs/design/g1.md") != "Publish this design\n" {
		t.Fatal("design did not reach main")
	}
}

type ownMergeGit struct {
	Git
	first, entered, release chan struct{}
}

func (g ownMergeGit) Fetch(ctx context.Context, remote, branch string) (gitops.CommandResult, error) {
	select {
	case <-g.first:
		close(g.entered)
		select {
		case <-g.release:
			return gitops.CommandResult{}, errors.New("merge fetch failed")
		case <-ctx.Done():
			return gitops.CommandResult{}, ctx.Err()
		}
	default:
		return g.Git.Fetch(ctx, remote, branch)
	}
}

func TestMergeUnlockWakes(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 20)
	f.transition("t1", graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
	updateDesign(t, f, "Deferred design\n")
	f.transition("t1", graph.Event{Kind: graph.Close, Reason: "only ancillary work"})
	g := ownMergeGit{Git: f.git, first: make(chan struct{}, 1), entered: make(chan struct{}), release: make(chan struct{})}
	g.first <- struct{}{}
	mergeDone := make(chan error, 1)
	a := &attemptState{task: f.task("t1"), base: f.base, candidate: f.base}
	r := startOwnRun(t, f, func() {
		f.e.deps.Git = g
		go func() { mergeDone <- f.e.merge(f.ctx, a) }()
		awaitSignal(t, g.entered) // the actual failed merge owns mergeMu
		f.e.curateDue <- struct{}{}
	})
	awaitSignal(t, r.ticks)
	f.e.mu.Lock()
	if len(curateRuns(t, f)) != 0 || len(f.calls("CommitGoalDesign")) != 0 {
		t.Error("work did not defer behind merge")
	}
	f.e.mu.Unlock()
	close(g.release)
	if err := <-mergeDone; err == nil {
		t.Fatal("merge did not fail")
	}
	// No clock advance or explicit Wake after the failed merge releases its lock.
	ownAwait(t, f, func() bool {
		goal, err := f.db.Goal(f.ctx, "g1")
		runs := curateRuns(t, f)
		return err == nil && goal.DesignPublished == store.DesignHash(goal.Design) && len(runs) == 1 && runs[0].Status == "succeeded"
	})
}

func TestMainAdvanceRetryWakes(t *testing.T) {
	t.Parallel()
	for _, unchecked := range []bool{false, true} {
		t.Run(map[bool]string{false: "temporary error", true: "not checked out"}[unchecked], func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			f.transition("t1", graph.Event{Kind: graph.Close, Reason: "only main advance"})
			head := commitOnMain(f, "main.txt", "new head\n")
			f.resetHead(f.base)
			err := errors.New("temporary checkout failure")
			if unchecked {
				err = gitops.ErrBranchNotCheckedOut
			}
			f.failNext("AdvanceBranch", err)
			at := f.clock.Now().Add(time.Minute)
			r := startOwnRun(t, f)
			awaitSignal(t, r.ticks)
			if unchecked {
				if n, _ := r.clock.counts(at); n != 0 {
					t.Fatal("unchecked branch reserved a retry")
				}
				if !f.e.retryReady("main") {
					t.Fatal("unchecked branch entered backoff")
				}
				return
			}
			ownTimer(t, f, r, at)
			for range 3 {
				ownPulse(t, f, r)
			}
			if len(f.calls("AdvanceBranch")) != 1 || f.head() != f.base {
				t.Fatal("main retried before deadline")
			}
			f.clock.advance(time.Minute)
			ownAwait(t, f, func() bool { return f.head() == head })
			if len(f.calls("AdvanceBranch")) != 2 {
				t.Fatal("main did not retry exactly once")
			}
		})
	}
}

func TestRebuildJudgmentRetryWakes(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"IsAncestor", "BuildChanged"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			f.transition("t1", graph.Event{Kind: graph.Close, Reason: "only build judgment"})
			enableBuild(f)
			head := commitOnMain(f, "docs/change.md", "docs only\n")
			f.failNext(method, errors.New("temporary git judgment failure"))
			at := f.clock.Now().Add(time.Minute)
			r := startOwnRun(t, f)
			ownTimer(t, f, r, at)
			for range 3 {
				ownPulse(t, f, r)
			}
			if len(f.calls(method)) != 1 {
				t.Fatal("judgment retried before deadline")
			}
			f.clock.advance(time.Minute)
			ownAwait(t, f, func() bool { return f.e.buildHead == head })
			if len(f.calls(method)) != 2 || f.e.building != nil {
				t.Fatal("judgment retry did not accept docs-only head")
			}
		})
	}
}

func TestRebuildWaitCapWakes(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	g := holdGate{entered: make(chan struct{}, 1), release: make(chan struct{})}
	f.deps.Gate = g
	enableBuild(f)
	r := startOwnRun(t, f)
	awaitSignal(t, g.entered)
	commitOnMain(f, "core/change.go", "package change\n")
	f.e.Wake()
	ownAwait(t, f, func() bool { return f.e.switching != nil })
	at := f.clock.Now().Add(rebuildWaitCap)
	ownTimer(t, f, r, at)
	f.clock.advance(rebuildWaitCap)
	var next *ErrRestartInto
	if err := r.finish(t); !errors.As(err, &next) {
		t.Fatalf("wait cap did not initiate replacement: %v", err)
	}
	if next.Binary == "" {
		t.Fatal("replacement has no binary")
	}
}

func TestRetroScheduleChangesWake(t *testing.T) {
	t.Parallel()
	f := newRetro(t)
	now := f.clock.Now().In(time.Local)
	at := time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, time.Local)
	f.clock.advance(at.Add(-time.Minute).Sub(f.clock.Now()))
	previous := at.AddDate(0, 0, -1)
	seedRetroRun(t, f, previous, previous.Add(time.Minute), "succeeded", RetroTrigger{Trigger: "schedule", Slot: previous})
	r := startOwnRun(t, f)
	ownTimer(t, f, r, at)
	f.e.settingsMu.Lock()
	f.e.deps.Retro.At = "10:00"
	f.e.settingsMu.Unlock()
	ownPulse(t, f, r)
	ownTimer(t, f, r, at.Add(time.Hour))
	ownAwait(t, f, func() bool { _, active := r.clock.counts(at); return active == 0 })
	f.e.settingsMu.Lock()
	f.e.deps.Retro.Every = "off"
	f.e.settingsMu.Unlock()
	ownPulse(t, f, r)
	ownAwait(t, f, func() bool {
		_, active := r.clock.counts(at.Add(time.Hour))
		return active == 0 && f.e.retroWake.IsZero()
	})
	f.clock.advance(2 * time.Hour)
	ownPulse(t, f, r)
	if len(retroRuns(t, f)) != 1 {
		t.Fatal("off schedule started a run")
	}
}

func TestRetroScheduleWakes(t *testing.T) {
	t.Parallel()
	f := newRetro(t)
	now := f.clock.Now().In(time.Local)
	at := time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, time.Local)
	f.clock.advance(at.Add(-time.Minute).Sub(f.clock.Now()))
	previous := at.AddDate(0, 0, -1)
	seedRetroRun(t, f, previous, previous.Add(time.Minute), "succeeded", RetroTrigger{Trigger: "schedule", Slot: previous})
	entered := make(chan struct{})
	f.provider.set("retro/retro", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	r := startOwnRun(t, f)
	ownTimer(t, f, r, at)
	for range 3 {
		ownPulse(t, f, r)
	}
	if len(retroRuns(t, f)) != 1 {
		t.Fatal("retro ran before 09:00")
	}
	f.clock.advance(time.Minute)
	awaitSignal(t, entered)
	runs := retroRuns(t, f)
	if len(runs) != 2 || runs[1].Status != "running" || !runs[1].StartedAt.Equal(at) {
		t.Fatalf("scheduled run: %+v", runs)
	}
}
