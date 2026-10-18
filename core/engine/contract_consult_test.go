package engine

import (
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
	"testing"
)

func newConsultFixture(t *testing.T) *fixture {
	f := newFixture(t, oneTask(), nil)
	f.write(".theora/roles/designer/agent.md", strings.Repeat("Decide from the design and reply. ", 180))
	f.deps.Roles.Designer = Role{Provider: "claude", Model: "designer", ContextTokens: 166667,
		Fallback: []codex.Target{{Provider: "xai", Model: "designer"}}}
	f.e = New(f.deps)
	f.e.consultOn = true
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("escalate", map[string]any{"reason": "Expand the allowed path", "to": "designer"})), nil
	})
	f.provider.set("t1/designer", consultReply)
	return f
}

func consultReply(context.Context, codex.Request, int) (codex.Response, error) {
	return response(toolCall("reply", map[string]any{"text": "The design requires the extra path"})), nil
}

func checkConsultHandover(t *testing.T, f *fixture, want bool) {
	got, err := TaskHandedOver(f.ctx, f.db, f.task("t1"))
	if err != nil || got != want {
		t.Fatalf("handed over=%v want=%v err=%v", got, want, err)
	}
}

func caseMaestroConsultsDesigner(t *testing.T) {
	t.Parallel()
	f := newConsultFixture(t)
	updateDesign(t, f, "Design intent: allow extra.txt for this Task.")
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("ask_user", map[string]any{"question": "May I add extra.txt?"})), nil
		}
		requireText(t, requestText(req), "# Operator answer", "Add extra.txt as designed")
		return writeSubmit("t1.txt", "done\n"), nil
	})
	f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		checkConsultHandover(t, f, false)
		if n == 0 {
			return response(toolCall("escalate", map[string]any{"reason": "Expand the allowed path", "to": "designer"})), nil
		}
		requireText(t, requestText(req), "# Operator messages", `"by":"designer"`, "The design requires the extra path")
		return response(toolCall("answer", map[string]any{"text": "Add extra.txt as designed"})), nil
	})
	f.provider.set("t1/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		checkConsultHandover(t, f, false)
		requireText(t, requestText(req), "# Design", "Design intent: allow extra.txt", "# Escalation", "Expand the allowed path")
		if req.Provider != "claude" || req.Model != f.deps.Roles.Designer.Model {
			t.Errorf("designer target: %+v", req)
		}
		if n == 0 {
			view, err := f.e.maestroGoal(f.ctx, "g1")
			if err != nil {
				t.Error(err)
				return codex.Response{}, err
			}
			var card map[string]any
			if err := json.Unmarshal([]byte(view.JSON), &card); err != nil {
				t.Error(err)
				return codex.Response{}, err
			}
			card["tasks"].([]any)[0].(map[string]any)["allowed"] = []string{"t1.txt", "extra.txt"}
			return response(toolCall("update_goal", map[string]any{"goal": card})), nil
		}
		return consultReply(f.ctx, req, n)
	})
	f.done()
	f.waitJobs()
	checkConsultSequence(t, f)
}

func checkConsultSequence(t *testing.T, f *fixture) {
	runs := f.runs("t1")
	maestro := runsAt(runs, "maestro")
	if len(maestro) != 3 {
		t.Fatalf("maestro: %+v", maestro)
	}
	checkConsultTrigger(t, f, maestro[1], "consult", maestro[0].ID)
	checkConsultTrigger(t, f, maestro[2], "message", 0)
	messages, err := f.db.OperatorMessages(f.ctx, ref(f.task("t1")))
	if err != nil || len(messages) != 1 || messages[0].RunID != maestro[1].ID || !strings.Contains(messages[0].Payload, `"by":"designer"`) {
		t.Fatalf("decision message: %+v %v", messages, err)
	}
	count, err := f.db.CountAutomaticMaestroRuns(f.ctx, ref(f.task("t1")))
	if err != nil || count != 1 {
		t.Fatalf("automatic count=%d %v", count, err)
	}
	checkConsultContinuation(t, runsAt(runs, "implement"))
	if !graph.CoversPath(f.task("t1").Allowed, "extra.txt") {
		t.Fatal("designer update_goal did not expand allowed")
	}
}

func checkConsultContinuation(t *testing.T, impl []store.Run) {
	if len(impl) != 2 {
		t.Fatalf("implement: %+v", impl)
	}
	var result struct {
		ContinuedFrom int64 `json:"continued_from"`
	}
	if err := json.Unmarshal([]byte(impl[1].Result), &result); err != nil {
		t.Fatal(err)
	}
	if result.ContinuedFrom != impl[0].ID || impl[0].Attempt != impl[1].Attempt || impl[0].Round != impl[1].Round || impl[0].BaseCommit != impl[1].BaseCommit || impl[0].Worktree != impl[1].Worktree {
		t.Fatalf("continuation: %+v %+v result=%+v", impl[0], impl[1], result)
	}
}

func caseConsultUnavailableHandsToHuman(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"running tell", "parent"} {
		for _, to := range []string{"", "human"} {
			t.Run(mode+"/to="+to, func(t *testing.T) {
				t.Parallel()
				checkConsultUnavailable(t, mode, to)
			})
		}
	}
}

func checkConsultUnavailable(t *testing.T, mode, to string) {
	f := newConsultFixture(t)
	if mode == "parent" {

		blockForMaestro(f, "t1")
	} else {
		entered := make(chan struct{})
		f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
			close(entered)
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		})
		f.tick()
		awaitSignal(t, f.waitCtx, entered)
		if f.task("t1").Status != graph.Running {
			t.Fatal("tell fixture is not running")
		}
		if err := f.db.Tell(f.ctx, ref(f.task("t1")), "Instruction conflicts with DESIGN", "human"); err != nil {
			t.Fatal(err)
		}
	}
	f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		for _, tool := range req.Tools {
			if tool.Name == "escalate" && strings.Contains(string(tool.Parameters), "designer") {
				t.Error("unavailable consultation advertised in schema")
			}
		}
		if mode == "running tell" {
			requireText(t, requestText(req), "Instruction conflicts with DESIGN")
		} else {
			requireText(t, requestText(req), "# Engine failure")
		}
		if n == 0 {
			return response(toolCall("escalate", map[string]any{"reason": "Ask designer", "to": "designer"})), nil
		}
		requireText(t, itemsText(req.Items), "tool_error: invalid escalation destination")
		args := map[string]any{"reason": "Operator decision"}
		if to != "" {
			args["to"] = to
		}
		return response(toolCall("escalate", args)), nil
	})
	kind := "message"
	if mode == "parent" {
		checkOnceDecision(t, MaestroOnce(f.ctx, f.deps, Trigger{Task: ref(f.task("t1"))}), "escalate")
		kind = "parent"
	} else {
		f.until(func() bool {
			runs := runsAt(f.runs("t1"), "maestro")
			return len(runs) == 1 && runs[0].Status == "succeeded"
		})
	}
	runs := runsAt(f.runs("t1"), "maestro")
	if len(runs) != 1 || runs[0].Status != "succeeded" || !strings.Contains(runs[0].Result, `"to":"human"`) || f.provider.count("t1/maestro") != 2 {
		t.Fatalf("unavailable consultation outcome: %+v", runs)
	}
	checkConsultTrigger(t, f, runs[0], kind, 0)
	if mode == "running tell" {
		for range 3 {
			f.tick()
		}
		if f.task("t1").Status != graph.Running || len(runsAt(f.runs("t1"), "maestro")) != 1 {
			t.Fatal("tell changed Task state or started another Maestro")
		}
	}
	if f.provider.count("t1/designer") != 0 {
		t.Fatal("unavailable consultation started")
	}
}

func caseConsultBudgetHandsToHuman(t *testing.T) {
	t.Parallel()
	for _, to := range []string{"", "human"} {
		t.Run("to="+to, func(t *testing.T) {
			t.Parallel()
			f := newConsultBudgetFixture(t)
			f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				for _, tool := range req.Tools {
					if tool.Name == "escalate" && strings.Contains(string(tool.Parameters), "designer") {
						t.Error("budget decision schema includes designer")
					}
				}
				if n == 0 {
					return response(toolCall("escalate", map[string]any{"reason": "Ask designer about budget", "to": "designer"})), nil
				}
				requireText(t, itemsText(req.Items), "tool_error: invalid escalation destination")
				args := map[string]any{"reason": "A person must decide the budget"}
				if to != "" {
					args["to"] = to
				}
				return response(toolCall("escalate", args)), nil
			})
			f.until(func() bool { return len(runsAt(f.runs("t1"), "maestro")) > 0 })
			f.waitJobs()
			runs := f.runs("t1")
			b := MaestroBlockingRun(runs)
			m := runsAt(runs, "maestro")[0]
			if b.Failure != graph.BudgetExhausted || m.Status != "succeeded" || !strings.Contains(m.Result, `"to":"human"`) || f.provider.count("t1/maestro") != 2 {
				t.Fatalf("budget decision: blocking=%+v maestro=%+v", b, m)
			}
			checkConsultHandover(t, f, true)

			m.Result = `{"action":"escalate","reason":"budget decision","to":"designer"}`
			c, err := f.e.consultTarget(f.ctx, f.task("t1"), []store.Run{b, m})
			if err != nil || c != nil {
				t.Fatalf("budget consult candidate: %+v %v", c, err)
			}
			for range 3 {
				f.tick()
			}
			f.waitJobs()
			if len(runsAt(f.runs("t1"), "maestro")) != 1 || f.provider.count("t1/designer") != 0 {
				t.Fatal("budget escalation started a consultation")
			}
		})
	}
}

func newConsultBudgetFixture(t *testing.T) *fixture {
	f := newConsultFixture(t)
	f.e.deps.Limits.MaxTotalTokens = 100
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			r := response(codex.Item{Kind: "message", Role: "assistant", Text: "unfinished concrete work"})
			r.Usage = codex.Usage{Output: 101}
			return r, nil
		}
		requireText(t, requestText(req), "Operator: budget granted")
		return writeSubmit("t1.txt", "done"), nil
	})
	return f
}

func checkConsultTrigger(t *testing.T, f *fixture, run store.Run, kind string, origin int64) {
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil || len(events) == 0 {
		t.Fatalf("events: %+v %v", events, err)
	}
	var note struct {
		Trigger struct {
			Kind   string `json:"kind"`
			Origin int64  `json:"consult_of"`
			Seq    int64  `json:"message_seq"`
		} `json:"maestro_trigger"`
	}
	if err := json.Unmarshal([]byte(events[0].Payload), &note); err != nil || events[0].Kind != "note" || note.Trigger.Kind != kind {
		t.Fatalf("first note: %+v %v", events[0], err)
	}
	if origin != 0 && (note.Trigger.Origin != origin || note.Trigger.Seq != 0) {
		t.Fatalf("consult origin: %+v", note)
	}
	if kind == "message" && note.Trigger.Seq == 0 {
		t.Fatal("message trigger lacks note seq")
	}
}
