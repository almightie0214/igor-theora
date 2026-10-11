package engine

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestE2ELandIncompleteWatchesReviewerAuth(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	f.e.deps.Roles.Reviewer.Provider = "xai"
	stamp := f.clock.Now()
	setAuthFileTime(t, f.dir, "codex", stamp)
	setAuthFileTime(t, f.dir, "xai", stamp)
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if req.Provider != "xai" {
			t.Error("landing did not use reviewer provider", req.Provider)
		}
		if n < 2 {
			return codex.Response{Status: "incomplete"}, nil
		}
		return passReview(), nil
	})
	enableRelease(f)
	run := waitRelease(f, 1)
	if run.Failure != graph.ProviderRejected || f.e.canStart() || f.e.authProvider != "xai" || f.e.authStage != "land" {
		t.Fatal("land did not pause for reviewer", run, f.e.authProvider)
	}
	setAuthFileTime(t, f.dir, "codex", stamp.Add(time.Hour))
	if f.e.canStart() {
		t.Fatal("implementer auth change lifted land pause")
	}
	setAuthFileTime(t, f.dir, "xai", stamp.Add(time.Minute))
	if !f.e.canStart() {
		t.Fatal("reviewer auth change did not lift land pause")
	}
	if run := waitRelease(f, 2); run.Status != "succeeded" {
		t.Fatal("landing did not continue", run)
	}
}

func TestLandProviderRejectionWatchesReviewerFallback(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Roles.Reviewer.Provider = "xai"
	f.deps.Roles.Reviewer.Fallback = []codex.Target{{Provider: "claude", Model: "fallback"}}
	f.deps.Roles.Implementer.Fallback = []codex.Target{{Provider: "other", Model: "unrelated"}}
	e := New(f.deps)
	stamp := f.clock.Now()
	for _, provider := range []string{"codex", "xai", "claude", "other"} {
		setAuthFileTime(t, f.dir, provider, stamp)
	}
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return codex.Response{}, &codex.ErrProviderRejected{Status: 401}
	})
	p := observedProvider{engine: e, task: "g1/t1", run: 1, stage: "land"}
	if _, err := p.Complete(f.ctx, codex.Request{Provider: "xai", Model: "reviewer", Items: []codex.Item{{Text: "# Landing"}}}); err == nil {
		t.Fatal("expected rejection")
	}
	e.pauseAuth("g1/t1", 1, "land", &codex.ErrProviderRejected{})
	if e.canStart() {
		t.Fatal("rejection did not pause admission")
	}
	setAuthFileTime(t, f.dir, "other", stamp.Add(time.Hour))
	if e.canStart() {
		t.Fatal("implementer fallback lifted land pause")
	}
	setAuthFileTime(t, f.dir, "claude", stamp.Add(time.Minute))
	if !e.canStart() {
		t.Fatal("reviewer fallback change did not lift pause")
	}
}
