package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
)

func TestRestartEmptyRoundOneChainStartsWithFullBudget(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	appendRestartEvent(t, f, a.runID, agent.ModelResponse, response(codex.Item{Kind: "message", Role: "assistant", Text: "Old conversation"}), f.clock.Now().Add(time.Minute))
	for i := 0; i < 2; i++ {
		startRestartContinuation(t, f, a)
		appendRestartEvent(t, f, a.runID, "note", map[string]string{"operator_message": "Delayed note"}, f.clock.Now().Add(24*time.Hour))
	}
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	next := f.e.continued[taskKey{"g1", "t1"}]
	if next == nil || next.conversation != nil || next.packetContext != "" || next.continuedFrom != 0 || next.spentTokens != 0 || next.spentDuration != 0 {
		t.Fatalf("empty chain reused conversation or budget: %+v %s", next, f.log.String())
	}
	checkEmptyChainSpec(t, f, next)
	f.done()
	if f.task("t1").Attempt != 1 || len(runsAt(f.runs("t1"), "prepare")) != 1 {
		t.Fatal("empty chain discarded attempt")
	}
}

func checkEmptyChainSpec(t *testing.T, f *fixture, next *attemptState) {
	spec := f.e.agentSpec(f.ctx, next, "implementer")
	if spec.Continued || spec.Prior != nil || spec.RoundMessage != "" || spec.Limits.MaxTotalTokens != f.deps.Limits.MaxTotalTokens || spec.Limits.MaxRunDuration != f.deps.Limits.MaxRunDuration {
		t.Fatalf("empty chain spec: %+v", spec)
	}
}

func TestRestartEmptyFixRunUsesRoundMessage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, stage   string
		continuations int
	}{
		{"gate run", "gate", 0}, {"review run", "review", 0},
		{"gate chain", "gate", 2}, {"review chain", "review", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stage := tc.stage
			f := newFixture(t, oneTask(), nil)
			_, a := seedRestartAttempt(t, f)
			seedEmptyFix(t, f, a, stage)
			a.round = 2
			runs := runsAt(f.runs("t1"), "implement")
			a.runID = runs[len(runs)-1].ID
			for i := 0; i < tc.continuations; i++ {
				startRestartContinuation(t, f, a)
			}
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			next := f.e.continued[taskKey{"g1", "t1"}]
			if next == nil || next.entry != stage || next.round != 1 || next.spentTokens != 0 || next.spentDuration != 0 || next.conversation == nil {
				t.Fatalf("empty fix chain: %+v %s", next, f.log.String())
			}
			if tc.continuations == 0 && next.continuedFrom != 0 {
				t.Fatalf("empty fix reused prior run: %+v", next)
			}
			if stage == "gate" {
				f.e.deps.Gate = &restartGate{failAt: 1}
			} else {
				f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
					if n == 1 {
						return rejectReview(), nil
					}
					return passReview(1), nil
				})
			}
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				last := req.Items[len(req.Items)-1].Text
				if !strings.HasPrefix(last, "# Round 2") || strings.Contains(last, "# Restart") {
					t.Errorf("new fix round: %s", last)
				}
				var dispositions []agent.Disposition
				if stage == "review" {
					dispositions = []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "already correct"}}
				}
				return response(toolCall("submit", map[string]any{"summary": "Fix task", "tests_run": []string{"fixture"}, "dispositions": dispositions})), nil
			})
			f.done()
			if f.task("t1").Attempt != 1 || len(runsAt(f.runs("t1"), "prepare")) != 1 {
				t.Fatal("empty fix chain discarded attempt")
			}
			if err := checkImplementOrder(f.runs("t1")); err != nil {
				t.Fatalf("repeated trigger left invalid run order: %v", err)
			}
		})
	}
}
