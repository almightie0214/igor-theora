package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestContextOverflowIsBudgetExhausted(t *testing.T) {
	t.Parallel()
	for _, provider := range []string{"codex", "claude"} {
		t.Run(provider, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1"}}, {ID: "t2", Touches: []string{"t2"}}}, nil)
			f.deps.Limits.MaxParallelTasks = 1
			f.deps.Limits.MaxAttempts = 1
			f.deps.Roles.Implementer.Provider = provider
			f.e = New(f.deps)
			path := "core/codex/testdata/context_overflow.sse"
			status := http.StatusOK
			if provider == "claude" {
				path, status = "core/claude/testdata/context_overflow.json", http.StatusBadRequest
			}
			// Fixture paths are relative to the repository; tests execute in core/engine.
			data, err := os.ReadFile("../" + strings.TrimPrefix(path, "core/"))
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				_, _ = w.Write(data)
			}))
			defer server.Close()
			auth := &codex.Auth{Provider: provider, AccessToken: "access", RefreshToken: "refresh", AccountID: "acct", UserAgent: "test", ExpiresAt: f.clock.Now().Add(time.Hour)}
			opts := codex.CodexOptions(auth)
			// Claude's HTTP 400 is classified by the shared transport before
			// protocol decoding; this test needs no Messages protocol hooks.
			opts.URL, opts.Now = server.URL, f.clock.Now
			client := codex.NewClient(auth, opts)
			f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
				return client.Complete(ctx, req)
			})
			f.until(func() bool { return f.task("t1").Status == graph.Blocked && f.task("t2").Status == graph.Done })
			runs := runsAt(f.runs("t1"), "implement")
			if len(runs) != 1 || runs[0].Status != "failed" || runs[0].Failure != graph.BudgetExhausted {
				t.Fatalf("runs: %+v", runs)
			}
			if f.task("t1").BlockedReason != "budget_exhausted" || !f.e.canStart() || strings.Contains(f.log.String(), "theora login") {
				t.Fatalf("overflow paused admission: %s", f.log.String())
			}
			if len(f.e.authNotified) != 0 {
				t.Fatal("overflow observed as auth failure")
			}
			if provider == "codex" {
				checkContextResponse(t, f, runs[0].ID)
			}
		})
	}
}

func checkContextResponse(t *testing.T, f *fixture, id int64) {
	events, err := f.db.Events(f.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind != "model_response" {
			continue
		}
		var resp codex.Response
		if err := json.Unmarshal([]byte(event.Payload), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.ErrorCode == "context_length_exceeded" && strings.Contains(resp.Error, "Your input exceeds") {
			return
		}
	}
	t.Fatal("stream error code or message lost")
}

func TestCodexCacheKeyStablePerAttempt(t *testing.T) {
	t.Parallel()
	deps := newPacketDeps(t, oneTask())
	e := New(deps)
	a := &attemptState{task: graph.Task{GoalID: "g1", ID: "t1", Attempt: 1}, worktree: deps.ProjectPath, round: 1}
	for i, role := range []string{"implementer", "reviewer", "implementer", "implementer", "reviewer"} {
		if i >= 2 {
			a.round = 2
		}
		if i == 3 {
			e = New(deps)
		} // fresh Engine, same attempt/round
		req := capturedPacketRequest(t, e, a, role)
		if want := "g1/t1/a1/" + role; req.CacheKey != want {
			t.Fatalf("run %s: key %q; want %q", req.RunID, req.CacheKey, want)
		}
	}
	runs, err := deps.Store.Runs(context.Background(), graph.TaskRef{GoalID: "g1", ID: "t1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	implements := runsAt(runs, "implement")
	if len(implements) != 3 || implements[0].Round != 1 || implements[1].Round != 2 || implements[2].Round != 2 {
		t.Fatalf("runs: %+v", implements)
	}
	if deps.Provider.(*testProvider).count("t1/reviewer") != 2 {
		t.Fatal("reviewer requests missing")
	}
	// The attempt, unlike a round or run ID, must change the cache partition.
	a.task.Attempt = 2
	if req := capturedPacketRequest(t, e, a, "implementer"); req.CacheKey != "g1/t1/a2/implementer" {
		t.Fatal("new attempt reused cache key", req.CacheKey)
	}
}
