package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func attemptRoundSource(t *testing.T, stage string, limit int) (*fixture, *attemptState, store.Run) {
	f := newFixture(t, oneTask(), nil)
	f.deps.Limits.MaxFixRounds = limit
	if stage == "gate" {
		f.setGate(gateArgs("fail"))
	} else {
		f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return rejectReview(), nil })
	}
	f.e = New(f.deps)
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Read the failed execution only. ", 180))
	f.write(".theora/roles/advisor/tools.md", "Read only; end with submit_advice.")
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("t1"), nil)
	if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if limit > 1 {
		f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				return writeSubmit("t1.txt", "first"), nil
			}
			return codex.Response{}, codex.ErrProviderUnavailable
		})
	}
	cause := f.e.rounds(f.ctx, a)
	if cause == nil {
		t.Fatal("fixture did not fail")
	}
	out := f.e.fail(f.ctx, a, cause)
	if out.err != nil {
		t.Fatal(out.err)
	}
	rows := runsAt(f.runs("t1"), stage)
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	return f, a, rows[0]
}

func prepareAttemptRoundChoice(t *testing.T, f *fixture, a *attemptState, source int64, state, target string) int64 {
	if state == "pending" {
		request, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
		if err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(request)
		designOK(t, err)
		child, err := f.db.StartAdvisor(f.ctx, source, request.SourceRun, "failure", string(body), f.clock.Now())
		if err != nil {
			t.Fatal(err)
		}
		return child.ID
	}
	if state != "confirmed" {
		return 0
	}
	if err := os.MkdirAll(target, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := f.e.attemptAdvice(f.ctx, a, source); err == nil {
		t.Fatal("file failure ignored")
	}
	original := laneRows(t, f, source)[0].ID
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	return original
}

func checkAttemptAdviceRounds(t *testing.T) {
	for _, row := range []struct {
		name, result, reason string
		later                bool
	}{
		{"missing terminal decision", `{}`, "", false},
		{"different blocked reason", `{}`, "review_rejected", false},
		{"later main execution", `{}`, "gate_failed", true},
		{"explicit null terminal decision", `{"attempt_end":null}`, "gate_failed", false},
		{"inconsistent terminal decision", `{"attempt_end":{"max_fix_rounds":2,"ordinary_rounds":1,"consuming":true}}`, "gate_failed", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			f, a, source := attemptAdviceFixture(t, "gate", graph.GateFailed, row.result)
			if row.reason != "" {
				scopeSQL(t, f, `UPDATE tasks SET status='blocked',blocked_reason=? WHERE goal_id='g1' AND id='t1'`, row.reason)
			}
			if row.later {
				designOK(t, f.e.openStage(f.ctx, a, "implement"))
			}
			if child, err := f.e.attemptAdvice(f.ctx, a, source); err == nil || child.ID != 0 {
				t.Fatal("missing terminal evidence became a successful decision", child, err)
			}
			if rows := laneRows(t, f, source); len(rows) != 0 {
				t.Fatal("missing evidence started judgment", rows)
			}
		})
	}
	for _, stage := range []string{"gate", "review"} {
		for _, state := range []string{"gap", "pending", "confirmed"} {
			t.Run(stage+"/"+state, func(t *testing.T) {
				kind := graph.GateFailed
				if stage == "review" {
					kind = graph.ReviewRejected
				}
				f, a, source := attemptAdviceFixture(t, stage, kind, `{"attempt_end":{"max_fix_rounds":1,"ordinary_rounds":1,"consuming":true}}`)
				f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
					var id int64
					fmt.Sscan(packetValue(req.Items[0].Text, "Request ID: "), &id)
					return response(attemptAdviceReply(id, "continue")), nil
				})
				target := filepath.Join(f.dir, ".theora", "decisions", "g1", "t1.md")
				original := prepareAttemptRoundChoice(t, f, a, source, state, target)
				before := f.provider.count("t1/reviewer")
				f.e.deps.Limits.MaxFixRounds = 3
				child, err := f.e.attemptAdvice(f.ctx, a, source)
				if err != nil || child.ID == 0 || (original != 0 && child.ID != original) {
					t.Fatal("settings reclassified terminal source", child, err)
				}
				if state == "confirmed" && f.provider.count("t1/reviewer") != before {
					t.Fatal("confirmed choice rejudged")
				}
				decisions, err := f.db.Decisions(f.ctx, ref(a.task))
				if err != nil || len(decisions) != 1 {
					t.Fatal(decisions, err)
				}
				body, err := os.ReadFile(target)
				if err != nil || !strings.Contains(string(body), fmt.Sprintf("D%d", decisions[0].Seq)) {
					t.Fatal(string(body), err)
				}
			})
		}
		t.Run(stage+"/continuation", func(t *testing.T) {
			f, a, source := attemptRoundSource(t, stage, 2)
			f.e.deps.Limits.MaxFixRounds = 1
			child, err := f.e.attemptAdvice(f.ctx, a, source.ID)
			if err != nil || child.ID != 0 || len(laneRows(t, f, source.ID)) != 0 {
				t.Fatal("settings consumed a completed continuation", child, err)
			}
			var value struct {
				End *attemptEnd `json:"attempt_end"`
			}
			if err := json.Unmarshal([]byte(source.Result), &value); err != nil || value.End == nil || value.End.Consuming {
				t.Fatal(source.Result, err)
			}
		})
	}
}
