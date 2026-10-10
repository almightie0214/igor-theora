package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

type waitingHosting struct {
	*testHosting
	entered chan struct{}
}

func (h waitingHosting) OpenPR(ctx context.Context, base, head string) (int, string, bool, bool, []gitops.CommandResult, error) {
	close(h.entered)
	<-ctx.Done()
	return 0, "", false, false, []gitops.CommandResult{{Argv: []string{"gh", "pr", "list"}, ExitCode: -1}}, ctx.Err()
}

func TestReleaseTickAndStop(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	h := enableRelease(f)
	entered := make(chan struct{})
	f.deps.Hosting = waitingHosting{h, entered}
	f.e = New(f.deps)
	f.tick()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("release did not reach Hosting")
	}
	// A second tick neither waits for gh nor opens another release worker.
	f.tick()
	if len(releaseRuns(f)) != 1 || f.e.release == nil {
		t.Fatal("release was not single tracked work")
	}
	if err := f.e.stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	run := releaseRuns(f)[0]
	if run.Status != "interrupted" || run.Failure != graph.Interrupted {
		t.Fatalf("stop: %+v", run)
	}
	if f.e.release != nil {
		t.Fatal("worker not collected by stop")
	}
	select {
	case <-f.e.wake:
	default:
		t.Fatal("release completion did not wake")
	}
}

func TestReleaseFetchFailure(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.done()
	h := enableRelease(f)
	f.gitCmd("--git-dir="+h.remote, "update-ref", "-d", "refs/heads/release")
	f.e = New(f.deps)
	run := waitRelease(f, 1)
	if run.Failure != "release_failed" {
		t.Fatal(run)
	}
	calls, _ := h.snapshot()
	if calls != "" {
		t.Fatal(calls)
	}
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	sawPush, sawFetch := false, false
	for _, event := range events {
		if event.Kind == "note" && strings.Contains(event.Payload, `"release_step":"push"`) {
			sawPush = true
		}
		if !strings.Contains(event.Payload, "fetch") || !strings.Contains(event.Payload, "release") {
			continue
		}
		sawFetch = true
		if strings.Contains(event.Payload, "stderr") || strings.Contains(event.Payload, "stdout") {
			t.Fatal("fetch leaked diagnostics")
		}
	}
	if !sawPush || !sawFetch {
		t.Fatalf("push/fetch events: %+v", events)
	}
}

func TestReleaseProviderRejectedWaitsForAuth(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	enableRelease(f)
	f.e.deps.Roles.Reviewer.Provider = "xai"
	f.provider.set("/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "login required"}
		}
		return passReview(), nil
	})
	first := waitRelease(f, 1)
	if first.Failure != graph.ProviderRejected {
		t.Fatal(first)
	}
	assertReleaseTreeGone(t, f)
	if f.e.canStart() {
		t.Fatal("auth pause absent")
	}
	for range 3 {
		f.tick()
	}
	if len(releaseRuns(f)) != 1 {
		t.Fatal("release retried before auth change")
	}
	f.write(".theora/config/xai-auth.json", "{}")
	second := waitRelease(f, 2)
	if second.Status != "succeeded" || releaseValue(t, second).MergedCommit == "" {
		t.Fatal(second)
	}
}

func TestReleaseRequiresMergedTask(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	enableRelease(f)
	if _, err := f.db.CloseGoal(f.ctx, "g1", "not needed", "human"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		f.tick()
	}
	if f.e.release != nil || len(releaseRuns(f)) != 0 {
		t.Fatal("release without a merged Task")
	}
	if strings.Count(f.log.String(), "release skipped: no merged Task") != 1 {
		t.Fatal(f.log.String())
	}
}
