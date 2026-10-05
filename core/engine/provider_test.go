package engine

import (
	"context"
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
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1"}}, {ID: "t2", Touches: []string{"t2"}}}, nil)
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
	f.write(".theora/config/codex-auth.json", "{}\n")
	f.done()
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
