package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestE2EProviderUnavailableBacksOffWithoutConsumingAttempt(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n < 3 || n == 4 {
			return codex.Response{}, codex.ErrProviderUnavailable
		}
		if n == 3 {
			return response(toolCall("read_file", map[string]any{"path": "base.txt"})), nil
		}
		return writeSubmit("t1.txt", "after outage\n"), nil
	})
	for i, delay := range []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute} {
		f.until(func() bool {
			return f.provider.count("t1/implementer") == i+1 && f.task("t1").Status == graph.ReadyStatus
		})
		if f.task("t1").Attempt != 1 {
			t.Fatal("outage consumed attempt")
		}
		f.clock.advance(delay - time.Second)
		f.tick()
		if f.provider.count("t1/implementer") != i+1 {
			t.Fatalf("backoff %v ended early", delay)
		}
		f.clock.advance(time.Second)
	}
	f.until(func() bool {
		return f.provider.count("t1/implementer") == 5 && f.task("t1").Status == graph.ReadyStatus
	})
	f.clock.advance(59 * time.Second)
	f.tick()
	if f.provider.count("t1/implementer") != 5 {
		t.Fatal("reset backoff ended early")
	}
	f.clock.advance(time.Second)
	f.done()
	if f.task("t1").Attempt != 1 {
		t.Error("outages changed attempt")
	}
}
func TestE2EProviderAuthFailurePausesNewAttempts(t *testing.T) {
	t.Parallel()
	for _, provider := range []string{"codex", "claude", "xai"} {
		t.Run(provider, func(t *testing.T) {
			f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1"}}, {ID: "t2", Touches: []string{"t2"}}}, nil)
			path := filepath.Join(f.dir, ".theora", "config", provider+"-auth.json")
			f.write(".theora/config/"+provider+"-auth.json", "{}\n")
			stamp := f.clock.Now()
			if err := os.Chtimes(path, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			f.deps.Limits.MaxParallelTasks = 1
			f.e = New(f.deps)
			f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "refresh failed"}
				}
				return writeSubmit("t1.txt", "authenticated\n"), nil
			})
			f.until(func() bool {
				return f.task("t1").Status == graph.ReadyStatus && f.provider.count("t1/implementer") == 1
			})
			for range 3 {
				f.clock.advance(time.Hour)
				f.tick()
			}
			if f.provider.count("t1/implementer") != 1 || len(f.runs("t2")) != 0 || f.task("t1").Attempt != 1 {
				t.Fatal("auth failure did not pause admission")
			}
			if strings.Count(f.log.String(), "theora login") != 1 {
				t.Errorf("login guidance not once: %s", f.log.String())
			}
			if !strings.Contains(f.log.String(), "refresh failed") {
				t.Errorf("rejection body missing from WARN: %s", f.log.String())
			}
			stamp = stamp.Add(time.Hour)
			if err := os.Chtimes(path, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			f.done()
			if f.provider.count("t1/implementer") != 2 || f.task("t1").Attempt != 1 || f.task("t2").Status != graph.Done {
				t.Fatalf("%s auth mtime change did not restart admission without consuming attempt", provider)
			}
		})
	}
}

func TestRoleProviderReachesRequest(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Roles.Reviewer.Provider = "xai"
	f.e = New(f.deps)
	f.done()
	f.provider.mu.Lock()
	defer f.provider.mu.Unlock()
	seen := map[string]bool{}
	for _, req := range f.provider.requests {
		want := "codex"
		if req.Model == "reviewer" {
			want = "xai"
		}
		if req.Provider != want {
			t.Errorf("%s Request.Provider = %q; want %q", req.Model, req.Provider, want)
		}
		seen[req.Model] = true
	}
	if !seen["implementer"] || !seen["reviewer"] {
		t.Fatalf("missing role requests: %v", seen)
	}
}

func TestAuthTimeUsesLatestProviderFile(t *testing.T) {
	root := t.TempDir()
	e := New(Deps{ProjectPath: root})
	if stamp := e.authTime(); !stamp.IsZero() {
		t.Fatalf("absent auth files: %v", stamp)
	}
	dir := filepath.Join(root, ".theora", "config")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	latest := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	for i, name := range []string{"xai", "claude", "codex"} {
		path := filepath.Join(dir, name+"-auth.json")
		if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		stamp := latest.Add(-time.Duration(i) * time.Hour)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		if got := e.authTime(); !got.Equal(latest) {
			t.Fatalf("latest mtime after adding %s = %v; want %v", name, got, latest)
		}
	}
}

func TestE2EAskUserBlocksAndAnswerContinues(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("ask_user", map[string]any{"question": "Which behavior?", "context": "Two valid choices"})), nil
		}
		requireText(t, req.Items[0].Text, "# Operator answer", "Which behavior?", "Use option A")
		return writeSubmit("t1.txt", "option A\n"), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	if task := f.task("t1"); task.Attempt != 1 || task.BlockedReason != "needs_input: Which behavior?" {
		t.Fatalf("wrong question state: %+v", task)
	}
	run, err := f.db.LastRun(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"}, "implement")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.db.AppendEvent(f.ctx, run.ID, "note", `{"operator_answer":{"Question":"Which behavior?","Answer":"Use option A"}}`, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.transition("t1", graph.Event{Kind: graph.Answer})
	f.done()
	if f.task("t1").Attempt != 1 {
		t.Fatal("answer consumed attempt")
	}
}
