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

func TestAttemptAdvice(t *testing.T) {
	for _, row := range []struct {
		name, stage, verdict, result string
		failure                      graph.Failure
	}{
		{"capture empty", "capture", "continue", "{}", graph.EmptyCandidate},
		{"capture internal", "capture", "split", `{"error":"capture failed"}`, graph.InternalError},
		{"capture conflict exhausted", "capture", "continue", `{"after_abort":{"base":"old","candidate":"tree"},"continue":{"kind":"conflict","base":"old"}}`, graph.MergeConflict},
		{"implement", "implement", "continue", "{}", graph.NoSubmit},
		{"human", "capture", "human", "{}", graph.EmptyCandidate},
	} {
		t.Run(row.name, func(t *testing.T) {
			f, a, source := attemptAdviceFixture(t, row.stage, row.failure, row.result)
			f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				requireText(t, requestText(req), "Parent run: "+fmt.Sprint(source), "Kind: failure", row.stage, string(row.failure), a.task.Spec)
				var id int64
				fmt.Sscan(packetValue(req.Items[0].Text, "Request ID: "), &id)
				if n == 0 {
					return advisorReply(id+1, "ok"), nil
				}
				call := attemptAdviceReply(id, row.verdict)
				call.CallID = "actual-choice"
				return response(call), nil
			})
			child, err := f.e.attemptAdvice(f.ctx, a, source)
			if err != nil {
				t.Fatal(err)
			}
			checkAttemptAdviceChoice(t, f, a, source, child, row.verdict)
			if row.verdict == "human" {
				questions, err := f.db.HumanQuestions(f.ctx, ref(a.task))
				if err != nil || len(questions) != 1 || questions[0].RunID != child.ID {
					t.Fatal("failure human question missing", questions, err)
				}
			}
			if f.task("t1").Attempt != 1 || f.task("t1").Status != graph.Running {
				t.Fatal("preparation applied the choice")
			}
			before := f.provider.count("t1/reviewer")
			if err := f.db.Close(); err != nil {
				t.Fatal(err)
			}
			f.db, err = store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
			if err != nil {
				t.Fatal(err)
			}
			f.deps.Store = f.db
			f.e = New(f.deps)
			again, err := f.e.attemptAdvice(f.ctx, a, source)
			if err != nil || again.ID != child.ID || f.provider.count("t1/reviewer") != before {
				t.Fatal("confirmed choice was rejudged", again, err)
			}
		})
	}
	t.Run("file publication and reprocessing", checkAttemptAdviceFile)
	t.Run("source qualification", checkAttemptAdviceSources)
	t.Run("cancel joins failed parent child", checkAttemptAdviceCancel)
	t.Run("provider failure is not continue", checkAttemptAdviceProvider)
	t.Run("terminal round settings", checkAttemptAdviceRounds)
	t.Run("publication errors close child", checkAttemptAdviceEnd)
	t.Run("failure output access", checkAttemptAdviceOutput)
}

func attemptAdviceFixture(t *testing.T, stage string, failure graph.Failure, result string) (*fixture, *attemptState, int64) {
	f, a, _, _ := advisorFixture(t)
	scopeSQL(t, f, "UPDATE run_control SET task_inputs_active=1 WHERE id=1")
	if stage != "implement" {
		if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
			t.Fatal(err)
		}
		if err := f.e.openStage(f.ctx, a, stage); err != nil {
			t.Fatal(err)
		}
	}
	source := a.runID
	if err := f.db.FinishRun(f.ctx, source, "failed", failure, result, store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	return f, a, source
}

func attemptAdviceReply(id int64, verdict string) codex.Item {
	args := map[string]any{"request_id": id, "verdict": verdict, "reason": "別の接近が必要", "instruction": "次の実装では所有境界を直す"}
	if verdict == "split" {
		args["split"] = map[string]any{"tasks": []any{map[string]any{"id": "small", "title": "小さい先行", "spec": "元の結果の一部を実装する", "deps": []string{}, "touches": []string{"small.go"}}}, "integration_spec": "元の完了条件を保持して統合する"}
	}
	if verdict == "human" {
		args["category"], args["need"], args["recommendation"] = "outcome", "結果を選ぶ", "元の結果を保つ"
	}
	return toolCall("submit_advice", args)
}

func checkAttemptAdviceChoice(t *testing.T, f *fixture, a *attemptState, source int64, child store.Run, verdict string) {
	if child.ParentRun != source || child.Stage != "advisor" || child.Status != "succeeded" || f.provider.count("t1/reviewer") != 2 {
		t.Fatal("failure source/child lost", child)
	}
	decisions, err := f.db.Decisions(f.ctx, ref(a.task))
	if err != nil || len(decisions) != 1 {
		t.Fatal(decisions, err)
	}
	d := decisions[0]
	if d.RunID != child.ID || d.CallID != "actual-choice" || !strings.Contains(d.Choice, verdict) {
		t.Fatal("decision author is not the submitting child", d)
	}
	body, err := os.ReadFile(filepath.Join(f.dir, ".theora", "decisions", "g1", "t1.md"))
	if err != nil || !strings.Contains(string(body), fmt.Sprintf("## D%d", d.Seq)) || !strings.Contains(string(body), "actual-choice") {
		t.Fatal("decision projection incomplete", string(body), err)
	}
	checkAdvisorUsage(t, f, a, child)
}

func checkAttemptAdviceFile(t *testing.T) {
	f, a, source := attemptAdviceFixture(t, "capture", graph.EmptyCandidate, "{}")
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		var id int64
		fmt.Sscan(packetValue(req.Items[0].Text, "Request ID: "), &id)
		return response(attemptAdviceReply(id, "continue")), nil
	})
	target := filepath.Join(f.dir, ".theora", "decisions", "g1", "t1.md")
	if err := os.MkdirAll(target, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := f.e.attemptAdvice(f.ctx, a, source); err == nil {
		t.Fatal("file failure reported success")
	}
	decisions, err := f.db.Decisions(f.ctx, ref(a.task))
	if err != nil || len(decisions) != 1 {
		t.Fatal("canonical decision not durable", decisions, err)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := f.e.resetDecisions(f.ctx); err != nil {
		t.Fatal(err)
	}
	child, err := f.e.attemptAdvice(f.ctx, a, source)
	if err != nil || child.Status != "succeeded" || f.provider.count("t1/reviewer") != 1 {
		t.Fatal("file repair rejudged the choice", child, err)
	}
	after, err := f.db.Decisions(f.ctx, ref(a.task))
	if err != nil || len(after) != 1 || after[0].Seq != decisions[0].Seq {
		t.Fatal("decision identity changed", after, err)
	}
	body, err := os.ReadFile(target)
	if err != nil || !strings.Contains(string(body), fmt.Sprintf("D%d", decisions[0].Seq)) {
		t.Fatal(string(body), err)
	}
}

func checkAttemptAdviceSources(t *testing.T) {
	for _, row := range []struct {
		name, stage, result string
		failure             graph.Failure
	}{
		{"provider", "implement", "{}", graph.ProviderUnavailable},
		{"limit", "implement", `{"budget":"limit"}`, graph.BudgetExhausted},
		{"publication unknown", "merge", `{"publication_unknown":true}`, graph.MergeRaced},
		{"fix round", "gate", `{"attempt_end":{"max_fix_rounds":2,"ordinary_rounds":1,"consuming":false}}`, graph.GateFailed},
		{"conflict round", "capture", `{"continue":{"kind":"conflict","base":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","previous_base":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","previous_candidate":"cccccccccccccccccccccccccccccccccccccccc"}}`, graph.MergeConflict},
	} {
		t.Run(row.name, func(t *testing.T) {
			f, a, source := attemptAdviceFixture(t, row.stage, row.failure, row.result)
			child, err := f.e.attemptAdvice(f.ctx, a, source)
			if err != nil || child.ID != 0 || len(laneRows(t, f, source)) != 0 || f.provider.count("t1/reviewer") != 0 {
				t.Fatal("non-consuming/continued result requested judgment", child, err)
			}
			events, err := f.db.Events(f.ctx, source)
			if err != nil {
				t.Fatal(err)
			}
			for _, event := range events {
				if strings.Contains(event.Payload, `"attempt_advice"`) {
					t.Fatal("non-consuming source request persisted")
				}
			}
		})
	}
}

func checkAttemptAdviceCancel(t *testing.T) {
	f, a, source := attemptAdviceFixture(t, "capture", graph.InternalError, "{}")
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	f.provider.set("t1/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		<-ctx.Done()
		close(canceled)
		select {
		case <-release:
		case <-f.waitCtx.Done():
		}
		return codex.Response{}, ctx.Err()
	})
	done := make(chan error, 1)
	go func() { _, err := f.e.attemptAdvice(ctx, a, source); done <- err }()
	awaitSignal(t, f.waitCtx, entered)
	cancel()
	awaitSignal(t, f.waitCtx, canceled)
	select {
	case <-done:
		t.Fatal("parent returned before child join")
	default:
	}
	close(release)
	if err := awaitSignal(t, f.waitCtx, done); err == nil {
		t.Fatal("cancellation lost")
	}
	rows := laneRows(t, f, source)
	if len(rows) != 1 || rows[0].Status != "interrupted" {
		t.Fatal("child left open", rows)
	}
}

func checkAttemptAdviceProvider(t *testing.T) {
	f, a, source := attemptAdviceFixture(t, "capture", graph.InternalError, "{}")
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return codex.Response{}, codex.ErrProviderUnavailable
	})
	child, err := f.e.attemptAdvice(f.ctx, a, source)
	if err == nil || child.Failure != graph.ProviderUnavailable {
		t.Fatal("provider failure was accepted as choice", child, err)
	}
	decisions, err := f.db.Decisions(f.ctx, ref(a.task))
	if err != nil || len(decisions) != 0 {
		t.Fatal("provider failure created a decision", decisions, err)
	}
	var value map[string]any
	if err := json.Unmarshal([]byte(child.Result), &value); err != nil || value["error"] == nil {
		t.Fatal("provider error missing", child.Result, err)
	}
}
