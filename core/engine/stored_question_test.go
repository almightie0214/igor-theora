package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestStoredQuestionReader(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"implement", "merge"} {
		for _, answered := range []bool{false, true} {
			t.Run(stage+fmt.Sprint(answered), func(t *testing.T) {
				t.Parallel()
				f, a := storedReaderStage(t, stage, answered)
				f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
					checkStoredReaderRequest(t, f, req)
					return writeSubmit("t1.txt", "답을 반영"), nil
				})
				other, err := store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
				if err != nil {
					t.Fatal(err)
				}
				defer other.Close()
				f.e = New(f.deps)
				if err := f.e.Reset(f.ctx); err != nil {
					t.Fatal(err)
				}
				task := f.task("t1")
				if task.Status != graph.Paused || task.PauseReason != graph.AnswerWait {
					t.Fatal(task)
				}
				if !answered {
					if err := other.AppendEvent(f.ctx, a.runID, "note", `{"operator_message":{"text":"큐 답 원문","by":"human"}}`, f.clock.Now()); err != nil {
						t.Fatal(err)
					}
				}
				f.done()
				checkStoredReaderDelivery(t, f, a)
			})
		}
	}
	for _, stage := range []string{"implement", "merge"} {
		for _, point := range []string{"before note", "before request", "after request then empty"} {
			t.Run("raw "+stage+" "+point, func(t *testing.T) { t.Parallel(); checkRawQuestionEntry(t, stage, point) })
		}
	}
	t.Run("raw merge after request", func(t *testing.T) { t.Parallel(); checkRawQuestionEntry(t, "merge", "after request") })
	for _, control := range []string{"unselected", "user_stop", "closed", "answer rollback"} {
		t.Run("raw answer "+control, func(t *testing.T) { t.Parallel(); checkRawAnswerControl(t, control) })
	}
	for _, scope := range []string{"task", "attempt", "round"} {
		t.Run("raw source "+scope, func(t *testing.T) { t.Parallel(); checkRawSourceScope(t, scope) })
	}
	t.Run("budget and retry", checkStoredReaderNotes)
	for _, saved := range []bool{false, true} {
		t.Run("merge restart "+fmt.Sprint(saved), func(t *testing.T) { checkStoredMergeRestart(t, saved) })
	}
}

// The writer-owned representation is seeded explicitly; opening the database
// and resetting the engine must not manufacture it.
func storedReaderStage(t *testing.T, stage string, answered bool) (*fixture, *attemptState) {
	f, a := storedReaderSource(t, stage)
	if err := f.e.openTaskGit(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, a.runID, "failed", graph.NeedsInput, `{"question":"保存済み質問"}`, store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if answered {
		appendRestartEvent(t, f, a.runID, agent.Note, map[string]any{"operator_answer": agent.OperatorAnswer{Question: "保存済み質問", Answer: "큐 답 원문"}}, f.clock.Now())
	}
	appendRestartEvent(t, f, a.runID, agent.Note, map[string]any{"stored_question": true, "human_question": map[string]string{"summary": "保存済み質問", "instruction": "선택", "reason": "needs_input"}}, f.clock.Now())
	taskInputSQL(t, f, `UPDATE tasks SET status='paused',blocked_reason='',pause_reason='answer_wait' WHERE goal_id='g1' AND id='t1'`)
	if answered {
		// The cutover writer connects the already stored operator_answer atomically.
		taskInputSQL(t, f, fmt.Sprintf(`INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_run,source_question) VALUES('g1','t1','human_answer','큐 답 원문','2026-10-06T00:00:00Z',%d,(SELECT MAX(seq) FROM events WHERE run_id=%d))`, a.runID, a.runID))
	}
	return f, a
}

func checkStoredReaderNotes(t *testing.T) {
	f, a := storedReaderStage(t, "implement", true)
	appendRestartEvent(t, f, a.runID, agent.Note, map[string]any{"budget_grant": map[string]string{"reason": "한도 승인"}}, f.clock.Now())
	if err := f.e.operatorAnswer(f.ctx, a, a.runID); err != nil {
		t.Fatal(err)
	}
	if a.packet.Operator == nil || a.packet.Operator.Question != "budget granted" {
		t.Fatal(a.packet.Operator)
	}
	ok, err := f.e.hasOperatorAnswer(f.ctx, a.runID)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	appendRestartEvent(t, f, a.runID, agent.Note, map[string]any{"operator_action": map[string]string{"action": "retry", "reason": "다시 판단"}}, f.clock.Now())
	if err := f.e.operatorAnswer(f.ctx, a, a.runID); err != nil {
		t.Fatal(err)
	}
	if a.packet.Operator == nil || !strings.Contains(a.packet.Operator.Answer, "다시 판단") {
		t.Fatal(a.packet.Operator)
	}
}

func storedReaderSource(t *testing.T, stage string) (*fixture, *attemptState) {
	f := newFixture(t, oneTask(), nil)
	if stage == "implement" {
		_, a := seedRestartAttempt(t, f)
		return f, a
	}
	a := seedMergeReady(t, f)
	if stage == "merge restart" {
		if err := f.e.openStage(f.ctx, a, "review"); err != nil {
			t.Fatal(err)
		}
		if err := f.db.FinishRun(f.ctx, a.runID, "failed", graph.ReviewRejected, `{"findings":[]}`, store.Usage{}, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		a.round++
		a.entry = "implement"
		f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
			return writeSubmit("t1.txt", "second round"), nil
		})
		if err := f.e.roundStages(f.ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.e.openStage(f.ctx, a, "merge"); err != nil {
		t.Fatal(err)
	}
	return f, a
}

func checkStoredReaderRequest(t *testing.T, f *fixture, req codex.Request) {
	inputs, err := f.db.TaskInputHistory(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
	if err != nil {
		t.Error(err)
		return
	}
	var id int64
	for _, input := range inputs {
		if input.Kind == "human_answer" && strings.HasSuffix(input.Body, "\nHuman answer:\n큐 답 원문") {
			id = input.ID
			break
		}
	}
	if id == 0 {
		t.Error("저장 답 입력 신원 없음")
		return
	}
	prefix := fmt.Sprintf("# Task input %d (human_answer)\n\n", id)
	count := 0
	for _, item := range req.Items {
		if item.Kind != "message" || item.Role != "user" {
			continue
		}
		if strings.HasPrefix(item.Text, prefix) {
			count++
			if answer := storedReaderAnswer(t, strings.TrimPrefix(item.Text, prefix)); answer != "큐 답 원문" {
				t.Errorf("Task 답: %q", answer)
			}
		} else if strings.Contains(item.Text, "큐 답 원문") {
			t.Errorf("큐 밖 user packet/feedback의 저장 답 재주입: %s", item.Text)
		}
	}
	if count != 1 {
		t.Errorf("입력 %d user message 개수=%d", id, count)
	}
}

func checkStoredReaderDelivery(t *testing.T, f *fixture, a *attemptState) {
	if err := checkImplementOrder(taskAttemptRuns(f.runs("t1"))); err != nil {
		t.Fatal(err)
	}
	inputs, err := f.db.TaskInputHistory(f.ctx, ref(a.task))
	if err != nil || len(inputs) != 1 {
		t.Fatal(inputs, err)
	}
	runs := runsAt(f.runs("t1"), "implement")
	_, delivered := blockedInputPositions(t, f)
	if len(runs) != 2 || delivered != runs[1].ID || runs[1].Attempt != a.task.Attempt || runs[1].Round != a.round || runs[1].Worktree != a.worktree || len(runsAt(f.runs("t1"), "prepare")) != 1 {
		t.Fatal("질문 재개 신원 변경", runs)
	}
}

func checkStoredMergeRestart(t *testing.T, saved bool) {
	f, a := storedReaderStage(t, "merge restart", true)
	prior, err := f.e.restartAttempt(f.ctx, f.task("t1"))
	if err != nil || prior == nil {
		t.Fatal(prior, err)
	}
	f.transition("t1", graph.Event{Kind: graph.Answer, AllDependenciesDone: true})
	for range 2 {
		prior.task = f.task("t1")
		if err := f.e.openStage(f.ctx, prior, "implement"); err != nil {
			t.Fatal(err)
		}
		if saved {
			saveStoredReaderRequest(t, f, prior)
		}
		f.e = New(f.deps)
		if err := f.e.Reset(f.ctx); err != nil {
			t.Fatal(err)
		}
		prior = f.e.continued[taskKey{"g1", "t1"}]
		if prior == nil || prior.round != a.round || prior.entry != "implement" {
			t.Fatal("빈 소비 재진입 복원 누락", prior, f.log.String())
		}
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		checkStoredReaderRequest(t, f, req)
		return writeSubmit("t1.txt", "after restart"), nil
	})
	f.done()
	checkStoredMergeDone(t, f, a)
}

func saveStoredReaderRequest(t *testing.T, f *fixture, prior *attemptState) {
	// Save through the real queue/request boundary before the simulated crash.
	spec := f.e.agentSpec(f.ctx, prior, "implementer")
	inputs, err := f.db.PendingTaskInputs(f.ctx, prior.runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(inputs) > 0 {
		req := codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: spec.Packet}, {Kind: "message", Role: "user", Text: fmt.Sprintf("# Task input %d (human_answer)\n\n%s", inputs[0].ID, inputs[0].Body)}}}
		data, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.db.AppendTaskRequest(f.ctx, prior.runID, string(data), []int64{inputs[0].ID}, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

func checkStoredMergeDone(t *testing.T, f *fixture, a *attemptState) {
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 5 || runs[4].Round != a.round || runs[4].Worktree != a.worktree || len(runsAt(f.runs("t1"), "prepare")) != 1 {
		t.Fatal(runs)
	}
	if err := checkImplementOrder(taskAttemptRuns(f.runs("t1"))); err != nil {
		t.Fatal(err)
	}
	_, delivered := blockedInputPositions(t, f)
	if delivered == 0 {
		t.Fatal("답 미전달")
	}
}

func checkRawSourceScope(t *testing.T, scope string) {
	f, a := rawReaderSource(t, "merge")
	if err := f.db.Answer(f.ctx, ref(a.task), "current answer", "human"); err != nil {
		t.Fatal(err)
	}
	foreign := store.Run{GoalID: "g1", TaskID: "t1", Attempt: a.task.Attempt, Round: a.round, Stage: "implement", Worktree: a.worktree, BaseCommit: a.base, CandidateCommit: a.candidate, StartedAt: f.clock.Now()}
	switch scope {
	case "task":
		if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "g2", Title: "Other"}, []graph.Task{{GoalID: "g2", ID: "t2", Title: "Other", Spec: "Other task", Status: graph.Pending}}, nil); err != nil {
			t.Fatal(err)
		}
		selectExecution(t, f, "task", "stop", "g2/t2")
		foreign.GoalID, foreign.TaskID = "g2", "t2"
	case "attempt":
		foreign.Attempt++
	case "round":
		foreign.Round--
	}
	id, err := f.db.StartRun(f.ctx, foreign)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, id, "interrupted", graph.Interrupted, fmt.Sprintf(`{"continued_from":%d}`, a.runID), store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if scope != "round" {
		appendRestartEvent(t, f, id, agent.Note, map[string]any{"operator_answer": agent.OperatorAnswer{Question: "foreign question", Answer: "foreign answer"}}, f.clock.Now())
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if strings.Contains(requestText(req), "foreign answer") {
			t.Error("foreign answer entered current request")
		}
		checkRawAnswerRequest(t, req, "raw merge question", "current answer")
		return writeSubmit("t1.txt", "scope checked"), nil
	})
	f.done()
	runs := runsAt(f.runs("t1"), "implement")
	last := runs[len(runs)-1]
	prepares, round := 1, a.round
	if scope == "round" {
		prepares, round = 2, 1
	}
	if len(runsAt(f.runs("t1"), "prepare")) != prepares || last.Attempt != a.task.Attempt || last.Round != round || continuedID(last) != 0 {
		t.Fatal("foreign source linked into current execution", runs, f.log.String())
	}
}

func checkRawAnswerControl(t *testing.T, fmode string) {
	f, a := rawReaderSource(t, "merge")
	if fmode == "answer rollback" {
		checkRawAnswerRollback(t, f, a)
		return
	}
	if err := f.db.Answer(f.ctx, ref(a.task), "control answer", "human"); err != nil {
		t.Fatal(err)
	}
	selectExecution(t, f, "task", "stop", "g1/t1")
	if fmode == "user_stop" {
		f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
		f.transition("t1", graph.Event{Kind: graph.UserStopped})
	} else if fmode == "closed" {
		f.transition("t1", graph.Event{Kind: graph.Close, Reason: "ended"})
	}
	before := f.task("t1")
	if fmode != "unselected" {
		if err := f.db.Answer(f.ctx, ref(a.task), "late answer", "human"); err == nil {
			t.Fatal("answer reopened stopped/closed execution")
		}
	}
	f.e = New(f.deps)
	f.tick()
	f.waitJobs()
	if after := f.task("t1"); after.Status != before.Status || after.PauseReason != before.PauseReason || len(runsAt(f.runs("t1"), "implement")) != 2 {
		t.Fatal("answer bypassed admission", after, before)
	}
}

func checkRawAnswerRollback(t *testing.T, f *fixture, a *attemptState) {
	taskInputSQL(t, f, `CREATE TRIGGER fail_raw_answer BEFORE UPDATE ON tasks WHEN NEW.status='ready' BEGIN SELECT RAISE(ABORT,'raw answer write failed'); END`)
	before, err := f.db.Events(f.ctx, a.runID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Answer(f.ctx, ref(a.task), "control answer", "human"); err == nil || !strings.Contains(err.Error(), "raw answer write failed") {
		t.Fatal("answer failure hidden", err)
	}
	after, err := f.db.Events(f.ctx, a.runID)
	if err != nil || fmt.Sprint(before) != fmt.Sprint(after) || f.task("t1").Status != graph.Blocked {
		t.Fatal("answer transaction did not roll back", before, after, err)
	}
}

// Empty stages model process-death cutpoints; main requests below are saved by
// normal Ready dispatch, not assembled by the fixture.
func checkRawQuestionEntry(t *testing.T, stage, point string) {
	f, a := rawReaderSource(t, stage)
	source := a.runID
	if err := f.db.Answer(f.ctx, ref(a.task), "raw merge answer", "human"); err != nil {
		t.Fatal(err)
	}
	if f.task("t1").Status != graph.ReadyStatus {
		t.Fatal("normal answer did not commit Ready")
	}
	before, err := f.db.Events(f.ctx, source)
	if err != nil || storedQuestionEvents(before) {
		t.Fatal("raw source changed", before, err)
	}
	if strings.HasPrefix(point, "before") {
		for range 2 {
			appendRawEmpty(t, f, a, point == "before request")
			reopenRawEntry(t, f)
		}
	} else {
		for range 2 {
			pauseRawRequest(t, f, a)
			reopenRawEntry(t, f)
			if point == "after request then empty" {
				appendRawEmpty(t, f, a, false)
				reopenRawEntry(t, f)
			}
		}
	}
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return passPacketReview(req), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		checkRawAnswerRequest(t, req, "raw "+stage+" question", "raw merge answer")
		if stage == "implement" {
			return response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "raw answer applied"}), toolCall("submit", map[string]any{"summary": "Apply answer", "tests_run": []string{"fixture"}, "dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "Checked the requested behavior"}}})), nil
		}
		return writeSubmit("t1.txt", "raw answer applied"), nil
	})
	f.done()
	checkRawEntryRuns(t, f, a, source)
	checkRawAnswerSource(t, f, source, "raw "+stage+" question", "raw merge answer")
	after, err := f.db.Events(f.ctx, source)
	if err != nil || fmt.Sprint(before) != fmt.Sprint(after) {
		t.Fatal("source events rewritten", before, after, err)
	}
}

func rawReaderSource(t *testing.T, stage string) (*fixture, *attemptState) {
	if stage == "merge" {
		f, a := storedReaderSource(t, "merge restart")
		if err := f.e.openTaskGit(f.ctx, a); err != nil {
			t.Fatal(err)
		}
		if err := f.db.FinishRun(f.ctx, a.runID, "failed", graph.NeedsInput, `{"question":"raw merge question"}`, store.Usage{}, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		gate, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: a.task.Attempt, Round: a.round, Stage: "gate", BaseCommit: a.base, CandidateCommit: a.candidate, Worktree: filepath.Join(f.dir, ".theora", "worktrees", "integration"), StartedAt: f.clock.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.db.FinishRun(f.ctx, gate, "succeeded", "", `{}`, store.Usage{}, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		f.transition("t1", graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "raw merge question", MaxAttempts: f.deps.Limits.MaxAttempts})
		return f, a
	}
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return rejectReview(), nil })
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "before question"), nil
		}
		return response(toolCall("ask_user", map[string]string{"question": "raw implement question"})), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	f.waitJobs()
	run := runsAt(f.runs("t1"), "implement")[1]
	return f, &attemptState{task: f.task("t1"), runID: run.ID, worktree: run.Worktree, base: run.BaseCommit, candidate: run.CandidateCommit, round: run.Round}
}

func appendRawEmpty(t *testing.T, f *fixture, a *attemptState, note bool) {
	if f.task("t1").Status == graph.ReadyStatus {
		f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	}
	runs := runsAt(f.runs("t1"), "implement")
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: a.task.Attempt, Round: a.round, Stage: "implement", BaseCommit: a.base, CandidateCommit: a.candidate, Worktree: a.worktree, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if note && runs[len(runs)-1].ID >= a.runID {
		appendRestartEvent(t, f, id, agent.Note, map[string]int64{"continued_from": runs[len(runs)-1].ID}, f.clock.Now())
	}
}

func pauseRawRequest(t *testing.T, f *fixture, a *attemptState) {
	sent := make(chan codex.Request, 1)
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		sent <- req
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.until(func() bool { return len(f.e.active) > 0 })
	j := f.e.active[taskKey{"g1", "t1"}]
	select {
	case req := <-sent:
		checkRawAnswerRequest(t, req, "", "raw merge answer")
		checkRawAnswerSavedRequest(t, f, *runByID(f.runs("t1"), a.runID), req)
	case out := <-j.done:
		j.done <- out
		t.Fatal("dispatch ended before main request", out, f.log.String())
	case <-f.waitCtx.Done():
		t.Fatal("main request not sent", f.log.String())
	}
	f.cancel()
	f.waitJobs()
}

func reopenRawEntry(t *testing.T, f *fixture) {
	f.cancel()
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	var err error
	f.db, err = store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	f.ctx, f.cancel = context.WithCancel(f.waitCtx)
	f.deps.Store = f.db
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	prior := f.e.continued[taskKey{"g1", "t1"}]
	if prior == nil || prior.entry != "implement" || prior.round != 2 {
		t.Fatal("raw answer fell back to prepare", prior, f.log.String())
	}
}

func checkRawEntryRuns(t *testing.T, f *fixture, a *attemptState, source int64) {
	if len(runsAt(f.runs("t1"), "prepare")) != 1 {
		t.Fatal("raw question opened prepare", f.runs("t1"))
	}
	if err := checkImplementOrder(taskAttemptRuns(f.runs("t1"))); err != nil {
		t.Fatal(err)
	}
	origin := runByID(f.runs("t1"), source)
	for _, run := range runsAt(f.runs("t1"), "implement") {
		if run.ID <= source {
			continue
		}
		if run.Attempt != a.task.Attempt || run.Round != a.round || run.Worktree != a.worktree || origin.Stage == "merge" && continuedID(run) == source {
			t.Fatal("question source used as implement identity", run)
		}
	}
}

func storedReaderAnswer(t *testing.T, body string) string {
	source, answer, ok := strings.Cut(body, "\nHuman answer:\n")
	if !ok || !strings.HasPrefix(source, "Human question ") || !strings.Contains(source, `"stored_question":true`) || !strings.Contains(source, `"summary":"保存済み質問"`) || !strings.Contains(source, "Answer source event ") {
		t.Errorf("저장 질문/답 출처 누락: %s", body)
	}
	return answer
}
