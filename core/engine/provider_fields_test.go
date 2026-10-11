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
	f := newFixture(t, oneTask(), nil)
	blocked := make(chan struct{})
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passReview(1), nil
	})
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "first\n"), nil
		}
		if n == 1 {
			close(blocked)
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		return response(toolCall("submit", map[string]any{"summary": "Keep candidate", "tests_run": []string{}, "dispositions": []any{map[string]any{"finding": 1, "action": "rejected", "reason": "Already correct"}}})), nil
	})
	stopped := make(chan error, 1)
	go func() { stopped <- f.e.Run(f.ctx) }()
	awaitSignal(t, blocked)
	f.cancel()
	checkStopped(t, stopped)
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	f.e = New(f.deps)
	go func() { stopped <- f.e.Run(f.ctx) }()
	f.done()
	f.cancel()
	checkStopped(t, stopped)
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 3 || runs[0].Round != 1 || runs[1].Round != 2 || runs[2].Round != 2 {
		t.Fatalf("runs: %+v", runs)
	}
	f.provider.mu.Lock()
	defer f.provider.mu.Unlock()
	for _, req := range f.provider.requests {
		want := "g1/t1/a1/" + req.Model
		if req.CacheKey != want {
			t.Fatalf("run %s: key %q; want %q", req.RunID, req.CacheKey, want)
		}
	}
	if f.provider.counts["t1/reviewer"] != 2 {
		t.Fatal("reviewer requests missing")
	}
}
