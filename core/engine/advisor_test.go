package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestAdvisorRun(t *testing.T) {
	t.Run("outcomes", checkAdvisorOutcomes)
	t.Run("parallel parent and ordered children", checkAdvisorOrder)
	t.Run("parent cancellation and join", checkAdvisorCancel)
	t.Run("stored result after stop", checkAdvisorStored)
	t.Run("reset pending child", checkAdvisorReset)
	t.Run("result rollback", checkAdvisorRollback)
	t.Run("source identity", checkAdvisorSourceIdentity)
}

func advisorFixture(t *testing.T) (*fixture, *attemptState, agent.Spec, *advisorQueue) {
	f := newFixture(t, oneTask(), nil)
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Judge only the supplied decision or question. ", 110))
	f.write(".theora/roles/advisor/tools.md", "Read only; end with submit_advice.")
	a := laneAttempt(t, f)
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	q := f.e.bindAdvisors(&spec, a)
	t.Cleanup(q.close)
	return f, a, spec, q
}

func advisorSource(t *testing.T, f *fixture, a *attemptState, kind, body string) agent.AdviceRequest {
	if kind == "decision" {
		d, err := f.db.RecordDecision(f.ctx, store.Decision{RunID: a.runID, Goal: "G-1", Task: "T-1", Attempt: 1, Round: 1, CallID: body, Situation: body, Choice: "keep ownership", Reason: "one writer"}, f.clock.Now())
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(map[string]any{"decision": d})
		return agent.AdviceRequest{ID: d.Seq, Kind: kind, Body: string(data)}
	}
	event, err := f.db.RecordDecisionQuestion(f.ctx, a.runID, body, body, "", 0, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	return agent.AdviceRequest{ID: event.Seq, Kind: kind, Body: event.Payload}
}

func advisorReply(id int64, verdict string) codex.Response {
	return response(toolCall("submit_advice", map[string]any{"request_id": id, "verdict": verdict, "summary": "상황 요약", "instruction": "소유 writer에서 처리한다", "reason": "사람의 권한이 필요하다", "category": "login", "need": "로그인 갱신", "recommendation": "PC에서 인증한다"}))
}

func checkAdvisorOutcomes(t *testing.T) {
	for _, verdict := range []string{"ok", "redirect", "answer", "human", "provider", "auth"} {
		t.Run(verdict, parallelFixtureBubble(func(t *testing.T) {

			f, a, spec, q := advisorFixture(t)
			kind := "decision"
			if verdict == "answer" || verdict == "human" {
				kind = "question"
			}
			request := advisorSource(t, f, a, kind, "원래 요청을 유지한다")
			a.compare = &compareMeta{Reviewer: Role{Provider: "claude", Model: "fixed-reviewer", ContextTokens: 120000, Fallback: []codex.Target{{Provider: "codex", Model: "review-fallback", ContextTokens: 100000}}}}
			q.owner = *a
			f.provider.set("T-1/fixed-reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				if req.Provider != "claude" || len(req.Fallback) != 1 || req.Fallback[0].Model != "review-fallback" || req.RunID == fmt.Sprint(a.runID) {
					t.Errorf("wrong child target or identity: %+v", req)
				}
				requireText(t, req.Items[0].Text, "Offline task lifecycle", "Implement T-1", "# Advisor request", request.Body)
				if verdict == "provider" {
					return codex.Response{Tried: []codex.Tried{{Provider: "claude", Model: "fixed-reviewer", Usage: codex.Usage{Input: 7, Output: 2, Known: codex.UsageKnown{Input: true, Output: true}}}}}, codex.ErrProviderUnavailable
				}
				if verdict == "auth" {
					return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "advisor authentication denied"}
				}
				return advisorReply(request.ID, verdict), nil
			})
			id, err := spec.RequestAdvice(f.ctx, request)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := spec.Join(f.ctx); err != nil {
				t.Fatal(err)
			}
			children := laneRows(t, f, a.runID)
			if len(children) != 1 || children[0].ID != id || children[0].Stage != "advisor" || children[0].ParentRun != a.runID {
				t.Fatal(children)
			}
			checkAdvisorOutcome(t, f, a, children[0], verdict)
		}))
	}
}

func checkAdvisorOutcome(t *testing.T, f *fixture, a *attemptState, child store.Run, verdict string) {
	wantInput := 1
	if verdict == "ok" || verdict == "human" {
		wantInput = 0
	}
	inputs, err := f.db.PendingTaskInputs(f.ctx, a.runID)
	if err != nil || len(inputs) != wantInput {
		t.Fatalf("inputs %+v error %v", inputs, err)
	}
	if verdict == "provider" || verdict == "auth" {
		if child.Status != "failed" || !strings.Contains(child.Result, "error") {
			t.Fatal("failure was not recorded", child)
		}
		checkAdvisorFailure(t, f, child, verdict)
		checkAdvisorUsage(t, f, a, child)
		return
	}
	if child.Status != "succeeded" || runUsage(t, f, child.ID) != (store.Usage{Input: 5, Output: 3, CachedInput: 2}) {
		t.Fatal(child)
	}
	checkAdvisorUsage(t, f, a, child)
}

func checkAdvisorFailure(t *testing.T, f *fixture, child store.Run, verdict string) {
	f.e.providerMu.Lock()
	defer f.e.providerMu.Unlock()
	if verdict == "provider" && (child.Failure != graph.ProviderUnavailable || f.e.backoff == 0 || runUsage(t, f, child.ID).Input != 7 || runUsage(t, f, child.ID).Output != 2) {
		t.Fatal("outage observation lost", child)
	}
	if verdict == "auth" && (child.Failure != graph.ProviderRejected || !f.e.authPaused || f.e.authStage != "advisor" || f.e.authRole().Model != "fixed-reviewer") {
		t.Fatal("reviewer authentication chain lost", child)
	}
}

func checkAdvisorUsage(t *testing.T, f *fixture, a *attemptState, child store.Run) {
	ledger, err := f.db.AttemptLedger(f.ctx, f.clock.Now().Add(-time.Hour), f.clock.Now().Add(time.Hour))
	if err != nil || len(ledger) != 1 || ledger[0].Review != runUsage(t, f, child.ID) || ledger[0].Implement != (store.Usage{}) {
		t.Fatalf("child usage attribution %+v %v", ledger, err)
	}
	events, err := f.db.Events(f.ctx, a.runID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind == agent.ModelResponse {
			t.Fatal("child response entered parent conversation")
		}
	}
}

func checkAdvisorOrder(t *testing.T) { synctest.Test(t, bubblecheckAdvisorOrder) }

func bubblecheckAdvisorOrder(t *testing.T) {
	f, a, spec, _ := advisorFixture(t)
	first := advisorSource(t, f, a, "decision", "first")
	second := advisorSource(t, f, a, "question", "second")
	entered, release, progressed := make(chan struct{}), make(chan struct{}), make(chan struct{})
	f.provider.set("T-1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
			return advisorReply(first.ID, "ok"), nil
		}
		requireText(t, req.Items[0].Text, "second")
		return advisorReply(second.ID, "answer"), nil
	})
	if _, err := spec.RequestAdvice(f.ctx, first); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, f.waitCtx, entered)
	if _, err := spec.RequestAdvice(f.ctx, second); err != nil {
		t.Fatal(err)
	}
	if f.provider.count("T-1/reviewer") != 1 {
		t.Fatal("second child bypassed first")
	}
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			close(progressed)
		}
		return response(toolCall("submit", map[string]any{"summary": "판단 합류", "tests_run": []string{}})), nil
	})
	spec.CheckSubmit, spec.SubmitNotice = nil, nil
	done := make(chan error, 1)
	go func() { _, err := agent.Run(f.ctx, spec); done <- err }()
	awaitSignal(t, f.waitCtx, progressed)
	close(release)
	if err := awaitSignal(t, f.waitCtx, done); err != nil {
		t.Fatal(err)
	}
	if f.provider.count("T-1/reviewer") != 2 || f.provider.count("T-1/implementer") != 2 {
		t.Fatal("parent did not continue or process join notice")
	}
}

func checkAdvisorCancel(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		t.Run(fmt.Sprint(deadline), fixtureBubble(func(t *testing.T) {
			f, a, spec, q := advisorFixture(t)
			request := advisorSource(t, f, a, "question", "wait")
			ctx, cancel := f.e.deps.Clock.WithTimeout(f.ctx, time.Minute)
			defer cancel()
			entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
			f.provider.set("T-1/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				close(entered)
				<-ctx.Done()
				close(canceled)
				select {
				case <-release:
				case <-f.waitCtx.Done():
				}
				return codex.Response{}, ctx.Err()
			})
			if _, err := spec.RequestAdvice(ctx, request); err != nil {
				t.Fatal(err)
			}
			awaitSignal(t, f.waitCtx, entered)
			if deadline {
				f.clock.advance(time.Minute)
			} else {
				cancel()
			}
			awaitSignal(t, f.waitCtx, canceled)
			done := make(chan struct{})
			go func() { spec.Close(); close(done) }()
			select {
			case <-done:
				t.Fatal("close returned before child finished")
			default:
			}
			close(release)
			awaitSignal(t, f.waitCtx, done)
			children := laneRows(t, f, a.runID)
			if len(children) != 1 || children[0].Status != "interrupted" || children[0].Failure != graph.Interrupted || q.recordError() != nil {
				t.Fatal(children, q.recordError())
			}
		}))
	}
}

func checkAdvisorStored(t *testing.T) { synctest.Test(t, bubblecheckAdvisorStored) }

func bubblecheckAdvisorStored(t *testing.T) {
	f, a, spec, _ := advisorFixture(t)
	seedHumanHistory(t, f)
	request := advisorSource(t, f, a, "decision", "redirect once")
	f.provider.set("T-1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return advisorReply(request.ID, "redirect"), nil
	})
	id, err := spec.RequestAdvice(f.ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := spec.Join(f.ctx); err != nil {
		t.Fatal(err)
	}
	spec.Close()
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	f.db, err = store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	f.deps.Store = f.db
	f.deps.Roles.Reviewer = Role{}
	f.e = New(f.deps)
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	f.e.afterSetupWait = cancel
	var next agent.Spec
	q := f.e.bindAdvisors(&next, a)
	defer q.close()
	again, err := next.RequestAdvice(ctx, request)
	if err != nil || again != id || f.provider.count("T-1/reviewer") != 1 || len(laneRows(t, f, a.runID)) != 1 {
		t.Fatalf("stored decision was rejudged: %d %v", again, err)
	}
	checkAdvisorStoredInput(t, f, a)
}

func checkAdvisorStoredInput(t *testing.T, f *fixture, a *attemptState) {
	inputs, err := f.db.PendingTaskInputs(f.ctx, a.runID)
	if err != nil || len(inputs) != 1 || inputs[0].Kind != "redirect" || !strings.Contains(inputs[0].Body, "소유 writer") {
		t.Fatal(inputs, err)
	}
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		assertTaskInputBodies(t, req, inputs[0].Body)
		requireText(t, requestText(req), "redirect")
		return writeSubmit("t1.txt", "stored direction"), nil
	})
	if _, err := agent.Run(f.ctx, taskInputSpec(f, a)); err != nil {
		t.Fatal(err)
	}
	pending, err := f.db.PendingTaskInputs(f.ctx, a.runID)
	if err != nil || len(pending) != 0 || f.provider.count("T-1/implementer") != 1 {
		t.Fatal("stored direction was not delivered once", pending, err)
	}
}

func checkAdvisorReset(t *testing.T) { synctest.Test(t, bubblecheckAdvisorReset) }

func bubblecheckAdvisorReset(t *testing.T) {
	f, a, _, _ := advisorFixture(t)
	request := advisorSource(t, f, a, "decision", "pending at shutdown")
	child, err := f.db.StartAdvisor(f.ctx, a.runID, request.ID, request.Kind, request.Body, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	children := laneRows(t, f, a.runID)
	if len(children) != 1 || children[0].Status != "interrupted" {
		t.Fatal("reset left child open", children)
	}
	f.provider.set("T-1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return advisorReply(request.ID, "ok"), nil
	})
	var next agent.Spec
	q := f.e.bindAdvisors(&next, a)
	defer q.close()
	id, err := next.RequestAdvice(f.ctx, request)
	if err != nil || id == child.ID {
		t.Fatal("unconfirmed request did not restart", id, err)
	}
	if _, err := next.Join(f.ctx); err != nil {
		t.Fatal(err)
	}
	if rows := laneRows(t, f, a.runID); len(rows) != 2 || rows[1].Status != "succeeded" {
		t.Fatal(rows)
	}
}

func checkAdvisorRollback(t *testing.T) { synctest.Test(t, bubblecheckAdvisorRollback) }

func bubblecheckAdvisorRollback(t *testing.T) {
	f, a, _, _ := advisorFixture(t)
	request := advisorSource(t, f, a, "decision", "atomic")
	child, err := f.db.StartAdvisor(f.ctx, a.runID, request.ID, request.Kind, request.Body, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	scopeSQL(t, f, "CREATE TRIGGER reject_advisor_input BEFORE INSERT ON task_inputs BEGIN SELECT RAISE(ABORT,'input failed'); END")
	data, _ := json.Marshal(map[string]any{"request_id": request.ID, "verdict": "redirect", "instruction": "writer owns it"})
	if err := f.db.FinishAdvisor(f.ctx, child.ID, "succeeded", "", string(data), f.clock.Now()); err == nil {
		t.Fatal("failed input write returned success")
	}
	rows := laneRows(t, f, a.runID)
	if rows[0].Status != "running" || rows[0].Result != "" {
		t.Fatal("run committed without its input", rows)
	}
	scopeSQL(t, f, "DROP TRIGGER reject_advisor_input")
	for i := 0; i < 2; i++ {
		if err := f.db.FinishAdvisor(f.ctx, child.ID, "succeeded", "", string(data), f.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM task_inputs WHERE kind='redirect'").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if _, err := f.db.StartAdvisor(f.ctx, a.runID, request.ID, "question", request.Body, f.clock.Now()); err == nil {
		t.Fatal("changed source identity accepted")
	}
	if _, err := f.db.StartAdvisor(f.ctx, a.runID, request.ID+999, request.Kind, request.Body, f.clock.Now()); err == nil || errors.Is(err, context.Canceled) {
		t.Fatal("foreign source accepted", err)
	}
}

// Runs carry lifecycle state; per-call usage is the authoritative token record.
func runUsage(t *testing.T, f *fixture, id int64) store.Usage {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var usage store.Usage
	if err := db.QueryRowContext(context.Background(), `SELECT COALESCE(SUM(input),0),COALESCE(SUM(output),0),COALESCE(SUM(cached_input),0) FROM usage WHERE run_id=? AND kind<>'judge'`, id).Scan(&usage.Input, &usage.Output, &usage.CachedInput); err != nil {
		t.Fatal(err)
	}
	return usage
}
