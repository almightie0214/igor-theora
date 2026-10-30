package engine

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func caseMaestroRetriesFailure(t *testing.T) {

	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Limits.MaxAttempts = 1
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return codex.Response{}, errors.New("Cannot choose output format")
		}
		return writeSubmit("t1.txt", "text\n"), nil
	})
	f.deps.Roles.Maestro.Effort, f.deps.Roles.Maestro.ServiceTier = "high", "priority"
	f.e = New(f.deps)
	prepareAttemptChoices(t, f)
	prepareTaskInputs(t, f)
	f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "# Goal", "Registered Goal JSON:", "# Task", "status: blocked", "attempt: 1", "blocked_reason: internal_error", "# History", "# Last failure", "Cannot choose output format", "# Usage", "# Operator messages", "# Maestro so far", "# Finish")
		if req.CacheKey != "g1/t1/maestro" || req.Effort != "high" || req.ServiceTier != "priority" {
			t.Errorf("maestro request: %+v", req)
		}
		path := filepath.Join(f.dir, ".theora", "worktrees", "maestro")
		if head := f.treeHead(path); head != f.base {
			t.Errorf("maestro head = %s", head)
		}
		if branch, _, err := f.git.Registration(f.ctx, path); err != nil || branch != "" {
			t.Errorf("maestro not detached: %s", branch)
		}
		return response(toolCall("retry", map[string]any{"reason": "Use text"})), nil
	})
	f.done()
	f.waitJobs()
	runs := runsAt(f.runs("t1"), "maestro")
	if len(runs) != 1 || runs[0].Attempt != 1 || runs[0].Round != 1 || runs[0].Status != "succeeded" || runs[0].Result != `{"action":"retry","reason":"Use text"}` {
		t.Fatalf("maestro runs: %+v", runs)
	}
	f.provider.mu.Lock()
	defer f.provider.mu.Unlock()
	var next string
	for _, req := range f.provider.requests {
		if req.Model == "implementer" {
			next = requestText(req)
		}
	}
	requireText(t, next, "Failure: internal_error", "# Operator answer", "retry — Use text")
	if _, err := os.Stat(runs[0].Worktree); !os.IsNotExist(err) {
		t.Fatalf("maestro checkout not removed: %v", err)
	}
}

func caseMaestroUpdatesGoalPatch(t *testing.T) {
	t.Parallel()
	f := newFixture(t, twoReviewTasks(), []graph.Edge{{From: "t1", To: "t2"}})
	f.deps.Limits.MaxAttempts = 1
	f.e = New(f.deps)
	prepareAttemptChoices(t, f)
	prepareTaskInputs(t, f)
	other := graph.Goal{ID: "g2", Title: "Other", Spec: "Other goal"}
	if err := f.db.AddGoal(f.ctx, other,
		[]graph.Task{{GoalID: "g2", ID: "other", Title: "Other", Spec: "Other work", Touches: []string{"other.txt"}, Status: graph.Pending}},
		[]graph.Edge{{GoalID: "g2", FromGoal: "g1", From: "t1", To: "other"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"g1","goal":{"related_goals":["g2"]}}`), "human"); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return codex.Response{}, errors.New("extra.txt is outside the scope")
		}
		return writeSubmit("t1.txt", "updated scope\n"), nil
	})
	var target, untouched graph.Task
	f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			_, body, ok := strings.Cut(req.Items[0].Text, "Registered Goal JSON:\n")
			var card map[string]json.RawMessage
			if err := json.NewDecoder(strings.NewReader(body)).Decode(&card); err != nil || !ok {
				t.Errorf("registered Goal JSON: %s %v", body, err)
			}
			var related []string
			if err := json.Unmarshal(card["related_goals"], &related); err != nil || !slices.Equal(related, []string{"g2"}) {
				t.Errorf("registered related_goals = %v: %v", related, err)
			}
			target, untouched = f.task("t1"), f.task("t2")
			if target.Status != graph.Blocked || target.BlockedReason != "internal_error" {
				t.Errorf("expected a failed Task: %+v", target)
			}
			return response(toolCall("update_goal", map[string]any{"goal": map[string]any{
				"id": "g1", "update": []any{map[string]any{"id": "t1", "allowed": []string{"t1.txt", "extra.txt"}, "touches": []string{"t1.txt", "extra.txt"}}},
			}})), nil
		case 1:
			if output := req.Items[len(req.Items)-1].Output; output != "ok" {
				t.Errorf("patch result = %q", output)
			}
			target.Allowed, target.Touches = []string{"t1.txt", "extra.txt"}, []string{"t1.txt", "extra.txt"}
			if got := f.task("t1"); briefJSON(got) != briefJSON(target) {
				t.Errorf("patch changed omitted Task fields: got %+v want %+v", got, target)
			}
			if got := f.task("t2"); briefJSON(got) != briefJSON(untouched) {
				t.Errorf("patch changed another Task: got %+v want %+v", got, untouched)
			}
			return response(toolCall("update_goal", map[string]any{"goal": map[string]any{"id": "g2", "goal": map[string]any{"title": "Must not change"}}})), nil
		default:
			requireText(t, req.Items[len(req.Items)-1].Output, "tool_error:", `update_goal must target this Task's Goal "g1"`)
			return response(toolCall("retry", map[string]any{"reason": "Use the expanded scope"})), nil
		}
	})
	f.done()
	f.waitJobs()
	runs := runsAt(f.runs("t1"), "maestro")
	if len(runs) != 1 || runs[0].Status != "succeeded" || runs[0].Result != `{"action":"retry","reason":"Use the expanded scope"}` || f.provider.count("t1/maestro") != 3 {
		t.Fatalf("patch did not continue through retry: %+v", runs)
	}
	if got, err := f.db.Goal(f.ctx, "g1"); err != nil || !slices.Equal(got.RelatedGoals, []string{"g2"}) {
		t.Fatalf("patch lost related_goals: %+v %v", got, err)
	}
	if got, err := f.db.Goal(f.ctx, "g2"); err != nil || got.Title != other.Title {
		t.Fatalf("other Goal changed: %+v %v", got, err)
	}
}

func caseMaestroTouchesCandidates(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	head := f.commit(map[string]string{"integrated.txt": "published\n"})
	f.moveMain(head)
	f.resetHead(f.base)
	actions := maestroActions{ctx: f.ctx, engine: f.e, task: ref(f.task("t1"))}
	err := actions.AddGoal([]byte(`{"id":"g2","title":"파일을 바꾼다","spec":"integrated.txt 파일을 바꾼다","tasks":[{"id":"change","title":"파일을 바꾼다","spec":"integrated.txt 파일을 바꾼다"}]}`))
	if err == nil {
		t.Fatal("missing touches accepted")
	}
	requireText(t, err.Error(), "touches_required", "후보: integrated.txt")
}

func caseMaestroRetryCap(t *testing.T) {

	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Limits.MaxAttempts = 1
	f.e = New(f.deps)
	prepareAttemptChoices(t, f)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("submit", map[string]any{"summary": "No changes", "tests_run": []string{}})), nil
	})
	f.provider.set("t1/maestro", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n < 3 {
			return response(toolCall("retry", map[string]any{})), nil
		}
		return response(toolCall("escalate", map[string]any{"reason": "Retry cap", "to": "human"})), nil
	})
	f.until(func() bool {
		runs := runsAt(f.runs("t1"), "maestro")
		return len(runs) == 3 && runs[2].Status == "succeeded"
	})
	f.waitJobs()
	count, err := f.db.CountMaestroRetries(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
	if err != nil || count != 2 || f.provider.count("t1/implementer") != 3 || f.task("t1").Status != graph.Blocked {
		t.Fatalf("retries=%d err=%v task=%+v", count, err, f.task("t1"))
	}
	runs := runsAt(f.runs("t1"), "maestro")
	events, err := f.db.Events(f.ctx, runs[2].ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range events {
		found = found || event.Kind == "tool_result" && strings.Contains(event.Payload, "already been retried twice")
	}
	if !found || !strings.Contains(runs[2].Result, "escalate") {
		t.Fatalf("third retry not rejected: %+v", events)
	}
}

func caseMaestroHandsToHuman(t *testing.T) {
	t.Parallel()
	for _, to := range []string{"", "human"} {
		t.Run("to="+to, func(t *testing.T) {
			f := approvedFixture(t)
			prepareTaskInputs(t, f)
			f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					for _, tool := range req.Tools {
						if tool.Name == "escalate" && strings.Contains(string(tool.Parameters), "designer") {
							t.Error("designer advertised")
						}
					}
					return response(toolCall("escalate", map[string]any{"reason": "Design choice", "to": "designer"})), nil
				}
				requireText(t, req.Items[len(req.Items)-1].Output, "invalid escalation destination")
				args := map[string]any{"reason": "Human choice"}
				if to != "" {
					args["to"] = to
				}
				return response(toolCall("escalate", args)), nil
			})
			f.until(func() bool {
				runs := runsAt(f.runs("t1"), "maestro")
				return len(runs) == 1 && runs[0].Status == "succeeded"
			})
			f.waitJobs()
			wantHanded(t, f, "t1", true)
			for range 3 {
				f.tick()
			}
			runs := runsAt(f.runs("t1"), "maestro")
			if len(runs) != 1 || runs[0].Result != "{\"action\":\"escalate\",\"reason\":\"Human choice\",\"to\":\"human\"}" {
				t.Fatalf("Maestro runs: %+v", runs)
			}
			events, err := f.db.Events(f.ctx, runs[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, event := range events {
				found = found || event.Kind == "note" && strings.Contains(event.Payload, "\"kind\":\"automatic\"")
				if strings.Contains(event.Payload, "\"kind\":\"consult\"") {
					t.Fatal(event)
				}
			}
			if !found {
				t.Fatal("missing automatic trigger")
			}
		})
	}
}

func caseMaestroHistoryOnly(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	inboxBlockFailure(f, "t1")
	inboxFailRun(f, "t1", "implement", graph.InternalError)
	id := inboxMaestro(f, "t1", `{"action":"escalate","to":"designer","reason":"Old design choice"}`)
	if err := f.e.startMaestro(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.e.maestro != nil || len(runsAt(f.runs("t1"), "maestro")) != 1 {
		t.Fatal("stored escalation scheduled consultation")
	}
	wantHanded(t, f, "t1", false)
	f.e = New(f.deps)
	prepareAttemptChoices(t, f)
	prepareTaskInputs(t, f)
	if err := f.e.startMaestro(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.e.maestro != nil {
		t.Fatal("restart scheduled consultation")
	}
	packet, err := f.e.maestroPacket(f.ctx, f.task("t1"), f.runs("t1"))
	if err != nil {
		t.Fatal(err)
	}
	requireText(t, packet, "Old design choice")
	if err := f.db.Tell(f.ctx, ref(f.task("t1")), "Judge again", "human"); err != nil {
		t.Fatal(err)
	}
	f.until(func() bool {
		runs := runsAt(f.runs("t1"), "maestro")
		return len(runs) == 2 && runs[1].Status == "succeeded"
	})
	f.waitJobs()
	wantHanded(t, f, "t1", true)
	runs := runsAt(f.runs("t1"), "maestro")
	if runs[0].ID != id || !strings.Contains(runs[0].Result, "Old design choice") {
		t.Fatal(runs)
	}
}
