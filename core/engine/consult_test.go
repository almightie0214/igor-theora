package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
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

// One tick starts the next worker; waiting without ticking exposes the durable
// boundary before the following Maestro can consume a consultation's message.
func consultStep(t *testing.T, f *fixture, kind string) store.Run {
	before := len(runsAt(f.runs("t1"), "maestro"))
	f.tick()
	f.waitJobs()
	runs := runsAt(f.runs("t1"), "maestro")
	if len(runs) != before+1 {
		t.Fatalf("expected one %s run, got %+v", kind, runs)
	}
	run := runs[len(runs)-1]
	checkConsultTrigger(t, f, run, kind, 0)
	return run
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

func checkConsultHandover(t *testing.T, f *fixture, want bool) {
	got, err := TaskHandedOver(f.ctx, f.db, f.task("t1"))
	if err != nil || got != want {
		t.Fatalf("handed over=%v want=%v err=%v", got, want, err)
	}
}

func TestE2EMaestroConsultsDesigner(t *testing.T) {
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

func TestConsultUnavailableHandsToHuman(t *testing.T) {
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
		// Even a consultable blocked Task cannot consult in the parent's
		// single-run execution context: only restart starts a child again.
		blockForMaestro(f, "t1")
	} else {
		f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		})
		f.until(func() bool { return f.task("t1").Status == graph.Running && f.provider.count("t1/implementer") == 1 })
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

func TestConsultOnByDefault(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	blockForMaestro(f, "t1")
	f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		found := false
		for _, tool := range req.Tools {
			if tool.Name == "escalate" {
				found = strings.Contains(string(tool.Parameters), "designer")
			}
		}
		if !found {
			t.Error("default Maestro schema lacks designer")
		}
		return response(toolCall("escalate", map[string]any{"reason": "Need design intent"})), nil
	})
	run := consultStep(t, f, "automatic")
	if !strings.Contains(run.Result, `"to":"designer"`) {
		t.Fatalf("default result: %s", run.Result)
	}
	checkConsultHandover(t, f, false)
}

func TestConsultOffKeepsHandover(t *testing.T) {
	t.Parallel()
	f := newConsultFixture(t)
	f.e.consultOn = false
	blockForMaestro(f, "t1")
	f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		for _, tool := range req.Tools {
			if tool.Name == "escalate" && strings.Contains(string(tool.Parameters), "designer") {
				t.Error("disabled schema includes designer")
			}
		}
		return response(toolCall("escalate", map[string]any{"reason": "Need a person"})), nil
	})
	run := consultStep(t, f, "automatic")
	if !strings.Contains(run.Result, `"to":"human"`) {
		t.Fatalf("result: %s", run.Result)
	}
	checkConsultHandover(t, f, true)
	for range 3 {
		f.tick()
	}
	if len(runsAt(f.runs("t1"), "maestro")) != 1 {
		t.Fatal("disabled consultation started")
	}
}

func TestConsultBudgetHandsToHuman(t *testing.T) {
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
			// Candidate selection also excludes an otherwise eligible designer
			// destination when the original blocked Task exhausted its budget.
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

func TestConsultBudgetKeepsMaestroGrant(t *testing.T) {
	t.Parallel()
	f := newConsultBudgetFixture(t)
	f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		for _, tool := range req.Tools {
			if tool.Name == "escalate" && strings.Contains(string(tool.Parameters), "designer") {
				t.Error("budget grant schema includes designer")
			}
		}
		return response(toolCall("grant_budget", map[string]any{"reason": "finish the concrete work"})), nil
	})
	f.done()
	f.waitJobs()
	runs := f.runs("t1")
	impl := runsAt(runs, "implement")
	if impl[0].Failure != graph.BudgetExhausted {
		t.Fatal("fixture did not exhaust implement budget", impl)
	}
	checkConsultContinuation(t, impl)
	maestro := runsAt(runs, "maestro")
	if len(maestro) != 1 || !strings.Contains(maestro[0].Result, `"action":"grant_budget"`) || f.provider.count("t1/designer") != 0 {
		t.Fatalf("budget grant left Maestro: %+v", maestro)
	}
	checkConsultHandover(t, f, false)
}

func TestConsultOnePerEscalate(t *testing.T) {
	t.Parallel()
	for _, restart := range []bool{false, true} {
		t.Run(fmt.Sprint(restart), func(t *testing.T) {
			t.Parallel()
			f := newConsultFixture(t)
			blockForMaestro(f, "t1")
			m := consultStep(t, f, "automatic")
			c := consultStep(t, f, "consult")
			checkConsultTrigger(t, f, c, "consult", m.ID)
			checkConsultHandover(t, f, false)
			if restart {
				f.e = New(f.deps)
				f.e.consultOn = true
			}
			f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
				return response(toolCall("reply", map[string]any{"text": "Understood"})), nil
			})
			consultStep(t, f, "message")
			for range 3 {
				f.tick()
			}
			if f.provider.count("t1/designer") != 1 {
				t.Fatal("same escalation consulted twice")
			}
		})
	}
}

func TestConsultFailureWakesMaestro(t *testing.T) {
	t.Parallel()
	for _, writeFails := range []bool{false, true} {
		t.Run(fmt.Sprint(writeFails), func(t *testing.T) {
			t.Parallel()
			f := newConsultFixture(t)
			blockForMaestro(f, "t1")
			m := consultStep(t, f, "automatic")
			f.provider.set("t1/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
				return response(toolCall("read_file", map[string]any{"path": "base.txt"})), nil
			})
			if writeFails {
				executionSQL(t, f, `CREATE TRIGGER deny_consult_note BEFORE INSERT ON events WHEN NEW.kind='note' AND json_extract(NEW.payload,'$.operator_message.by')='engine' BEGIN SELECT RAISE(ABORT,'message denied'); END`)
			}
			c := consultStep(t, f, "consult")
			if writeFails {
				if c.Status != "running" || c.Result != "" {
					t.Fatalf("failed atomic write: %+v", c)
				}
				executionSQL(t, f, `DROP TRIGGER deny_consult_note`)
				f.e = New(f.deps)
				f.e.consultOn = true
				f.provider.set("t1/designer", consultReply)
				next := consultStep(t, f, "consult")
				checkConsultTrigger(t, f, next, "consult", m.ID)
				old := runsAt(f.runs("t1"), "maestro")[1]
				if old.Failure != graph.Interrupted {
					t.Fatalf("reset: %+v", old)
				}
				return
			}
			if c.Failure != graph.NoProgress {
				t.Fatalf("consult failure: %+v", c)
			}
			messages, err := f.db.OperatorMessages(f.ctx, ref(f.task("t1")))
			if err != nil || len(messages) != 1 || messages[0].RunID != c.ID {
				t.Fatalf("messages: %+v %v", messages, err)
			}
			requireText(t, messages[0].Payload, `"by":"engine"`, "consult failed: no_progress")
			m2 := consultStep(t, f, "message")
			f.provider.set("t1/designer", consultReply)
			c2 := consultStep(t, f, "consult")
			checkConsultTrigger(t, f, c2, "consult", m2.ID)
		})
	}
}

func TestConsultCapHandsToHuman(t *testing.T) {
	t.Parallel()
	f := newConsultFixture(t)
	b := blockForMaestro(f, "t1")
	consultStep(t, f, "automatic")
	consultStep(t, f, "consult")
	checkConsultHandover(t, f, false)
	consultStep(t, f, "message")
	f.provider.set("t1/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("read_file", map[string]any{"path": "base.txt"})), nil
	})
	consultStep(t, f, "consult")
	checkConsultHandover(t, f, false)
	consultStep(t, f, "message")
	for range 3 {
		f.tick()
	}
	checkConsultHandover(t, f, true)
	if runs := f.runs("t1"); MaestroBlockingRun(runs).ID != b || len(runsAt(runs, "maestro")) != 5 {
		t.Fatalf("cap: %+v", runs)
	}
	count, err := f.db.CountConsultRuns(f.ctx, ref(f.task("t1")), b)
	if err != nil || count != 2 {
		t.Fatalf("consult count=%d %v", count, err)
	}
}

func TestConsultEscalateHandsToHuman(t *testing.T) {
	t.Parallel()
	for _, explicit := range []bool{false, true} {
		t.Run(fmt.Sprint(explicit), func(t *testing.T) {
			t.Parallel()
			f := newConsultFixture(t)
			blockForMaestro(f, "t1")
			f.provider.set("t1/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
				args := map[string]any{"reason": "User must decide"}
				if explicit {
					args["to"] = "human"
				}
				return response(toolCall("escalate", args)), nil
			})
			consultStep(t, f, "automatic")
			c := consultStep(t, f, "consult")
			if !strings.Contains(c.Result, `"to":"human"`) {
				t.Fatalf("result: %s", c.Result)
			}
			checkConsultHandover(t, f, true)
			for range 3 {
				f.tick()
			}
			if len(runsAt(f.runs("t1"), "maestro")) != 2 {
				t.Fatal("human escalation retriggered")
			}
		})
	}
}

func TestConsultTransientRestarts(t *testing.T) {
	t.Parallel()
	for _, kind := range []graph.Failure{graph.ProviderUnavailable, graph.ProviderRejected, graph.Interrupted} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			f := newConsultFixture(t)
			b := blockForMaestro(f, "t1")
			m := consultStep(t, f, "automatic")
			stamp := f.clock.Now()
			for _, provider := range []string{"codex", "claude", "xai"} {
				setAuthFileTime(t, f.dir, provider, stamp)
			}
			entered := make(chan struct{})
			f.provider.set("t1/designer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				switch kind {
				case graph.ProviderUnavailable:
					return codex.Response{}, codex.ErrProviderUnavailable
				case graph.ProviderRejected:
					return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "designer rejected"}
				default:
					close(entered)
					<-ctx.Done()
					return codex.Response{}, ctx.Err()
				}
			})
			if kind == graph.Interrupted {
				f.tick()
				<-entered
				f.e.maestro.cancel()
				f.waitJobs()
			} else {
				consultStep(t, f, "consult")
			}
			c := runsAt(f.runs("t1"), "maestro")[1]
			if c.Failure != kind {
				t.Fatalf("failure: %+v", c)
			}
			count, err := f.db.CountConsultRuns(f.ctx, ref(f.task("t1")), b)
			if err != nil || count != 0 {
				t.Fatalf("transient counted=%d %v", count, err)
			}
			used, err := f.db.ConsultOf(f.ctx, m.ID)
			if err != nil || used {
				t.Fatalf("origin consumed=%v %v", used, err)
			}
			if kind == graph.ProviderRejected {
				if f.e.canStart() {
					t.Fatal("designer rejection did not pause admission")
				}
				setAuthFileTime(t, f.dir, "codex", stamp.Add(time.Hour))
				if f.e.canStart() {
					t.Fatal("Maestro credentials lifted designer pause")
				}
				setAuthFileTime(t, f.dir, "xai", stamp.Add(2*time.Hour))
			}
			if kind == graph.ProviderUnavailable {
				if f.e.canStart() {
					t.Fatal("no outage backoff")
				}
				f.clock.advance(f.deps.Limits.ProviderBackoffInitial)
			}
			if !f.e.canStart() {
				t.Fatal("transient admission did not reopen")
			}
			f.provider.set("t1/designer", consultReply)
			next := consultStep(t, f, "consult")
			checkConsultTrigger(t, f, next, "consult", m.ID)
		})
	}
}

func TestRunRequestBlocksConsult(t *testing.T) {
	t.Parallel()
	f := newConsultFixture(t)
	b := blockForMaestro(f, "t1")
	f.e.consultOn = false
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("escalate", map[string]any{"reason": "Approve command", "to": "human"})), nil
	})
	e := consultStep(t, f, "automatic")
	if err := f.db.AppendEvent(f.ctx, b, "note", fmt.Sprintf(`{"run_request":{"maestro_run":%d}}`, e.ID), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	events, err := f.db.Events(f.ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	seq := events[len(events)-1].Seq
	checkConsultHandover(t, f, true)
	if err := f.db.Tell(f.ctx, ref(f.task("t1")), "Ask the designer", "human"); err != nil {
		t.Fatal(err)
	}
	f.e.consultOn = true
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("escalate", map[string]any{"reason": "Design question", "to": "designer"})), nil
	})
	m := consultStep(t, f, "message")
	for range 3 {
		f.tick()
	}
	if len(runsAt(f.runs("t1"), "maestro")) != 2 {
		t.Fatal("open command request did not block consultation")
	}
	if err := f.db.AppendEvent(f.ctx, b, "note", fmt.Sprintf(`{"run_result":{"request":%d}}`, seq), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	c := consultStep(t, f, "consult")
	checkConsultTrigger(t, f, c, "consult", m.ID)
}

func TestConsultHoldsDuringRebuild(t *testing.T) {
	t.Parallel()
	f := newConsultFixture(t)
	blockForMaestro(f, "t1")
	consultStep(t, f, "automatic")
	f.e.switching = &buildReady{head: f.base, binary: "next", since: f.clock.Now()}
	// A separate tracked read keeps the switch pending without invoking a build.
	f.e.brief = &backgroundJob{done: make(chan error, 1), cancel: func() {}}
	f.tick()
	if len(runsAt(f.runs("t1"), "maestro")) != 1 {
		t.Fatal("consult started during switch")
	}
	f.e.brief = nil
	f.e.switching = nil
	entered, release := make(chan struct{}), make(chan struct{})
	f.provider.set("t1/designer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		close(entered)
		select {
		case <-release:
			return consultReply(ctx, req, n)
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.tick()
	<-entered
	f.e.switching = &buildReady{head: f.base, binary: "next", since: f.clock.Now()}
	if !f.e.readWorkersActive() {
		t.Fatal("consult not tracked for rebuild")
	}
	f.tick() // Would return ErrRestartInto if the consult were not tracked.
	close(release)
	f.waitJobs()
	f.e.switching = nil
}

func TestConsultReplyWriteFailure(t *testing.T) {
	t.Parallel()
	f := newConsultFixture(t)
	blockForMaestro(f, "t1")
	m := consultStep(t, f, "automatic")
	executionSQL(t, f, `CREATE TRIGGER deny_consult_reply BEFORE INSERT ON events WHEN NEW.kind='note' AND json_extract(NEW.payload,'$.operator_message.by')='designer' BEGIN SELECT RAISE(ABORT,'reply denied'); END`)
	c := consultStep(t, f, "consult")
	if c.Status != "running" || c.Result != "" {
		t.Fatalf("reply published without message: %+v", c)
	}
	messages, err := f.db.OperatorMessages(f.ctx, ref(f.task("t1")))
	if err != nil || len(messages) != 0 {
		t.Fatalf("rolled-back messages: %+v %v", messages, err)
	}
	executionSQL(t, f, `DROP TRIGGER deny_consult_reply`)
	f.e = New(f.deps)
	f.e.consultOn = true
	next := consultStep(t, f, "consult")
	checkConsultTrigger(t, f, next, "consult", m.ID)
	old := runsAt(f.runs("t1"), "maestro")[1]
	if old.Failure != graph.Interrupted {
		t.Fatalf("restart did not close failed publication: %+v", old)
	}
	consultStep(t, f, "message")
}

func TestConsultRunsClosedAtStart(t *testing.T) {
	t.Parallel()
	f := newConsultFixture(t)
	blockForMaestro(f, "t1")
	m := consultStep(t, f, "automatic")
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "maestro", Attempt: 1, Round: 2, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.RecordMaestroTrigger(f.ctx, id, "consult", 0, f.clock.Now(), m.ID); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.deps)
	f.e.consultOn = true
	c := consultStep(t, f, "consult")
	old := runsAt(f.runs("t1"), "maestro")[1]
	if old.ID != id || old.Failure != graph.Interrupted {
		t.Fatalf("startup run: %+v", old)
	}
	checkConsultTrigger(t, f, c, "consult", m.ID)
}
