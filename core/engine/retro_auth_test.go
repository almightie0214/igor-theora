package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestRetroIncompleteWaitsForItsProviderAuth(t *testing.T) {
	t.Parallel()
	f := newRetro(t)
	f.e.deps.Roles.Implementer.Provider = "codex"
	f.e.deps.Roles.Retro.Provider = "xai"
	f.e.deps.Retro.Every = "off"
	stamp := f.clock.Now()
	setAuthFileTime(t, f.dir, "codex", stamp)
	setAuthFileTime(t, f.dir, "xai", stamp)
	f.provider.set("retro/retro", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if req.Provider != "xai" {
			t.Errorf("retro used %s instead of xai", req.Provider)
		}
		if n < 2 {
			return codex.Response{Status: "incomplete"}, nil
		}
		return response(toolCall("submit_cards", agent.Cards{Cards: []agent.Card{}})), nil
	})
	f.write(".theora/retro/run-now", "")
	f.tick()
	waitRetro(t, f)
	assertRetroAuthFailure(t, f)
	// Leave a new request pending; unrelated credentials must not admit it.
	f.write(".theora/retro/run-now", "")
	setAuthFileTime(t, f.dir, "codex", stamp.Add(time.Hour))
	f.tick()
	if f.e.canStart() || len(retroRuns(t, f)) != 1 || f.provider.count("retro/retro") != 2 {
		t.Fatal("codex credentials lifted xai pause")
	}
	if _, err := os.Stat(filepath.Join(f.dir, ".theora", "retro", "run-now")); err != nil {
		t.Fatalf("request consumed during pause: %v", err)
	}
	setAuthFileTime(t, f.dir, "xai", stamp.Add(time.Hour))
	f.tick()
	waitRetro(t, f)
	runs := retroRuns(t, f)
	if len(runs) != 2 || runs[1].Status != "succeeded" || f.provider.count("retro/retro") != 3 || f.e.authPaused || readState(t, f).AuthPaused != nil {
		t.Fatalf("xai credentials did not admit retro: %+v", runs)
	}
	if _, err := os.Stat(filepath.Join(f.dir, ".theora", "retro", "run-now")); !os.IsNotExist(err) {
		t.Fatalf("admitted request not consumed: %v", err)
	}
}

func assertRetroAuthFailure(t *testing.T, f *fixture) {
	runs := retroRuns(t, f)
	if len(runs) != 1 || runs[0].Status != "failed" || runs[0].Failure != graph.ProviderRejected || f.provider.count("retro/retro") != 2 {
		t.Fatalf("repeated incomplete did not fail retro: %+v", runs)
	}
	if f.e.canStart() || !f.e.authPaused || f.e.authProvider != "xai" || f.e.authStage != "retro" {
		t.Fatalf("wrong auth pause: paused=%t provider=%s stage=%s", f.e.authPaused, f.e.authProvider, f.e.authStage)
	}
	state := readState(t, f)
	if state.AuthPaused == nil || state.AuthPaused.Provider != "xai" {
		t.Fatalf("wrong published pause: %+v", state.AuthPaused)
	}
}
