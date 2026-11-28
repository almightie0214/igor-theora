package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestHumanAnswerWait(t *testing.T) {
	t.Parallel()
	t.Run("expiry and answer dispatch", checkHumanExpiry)
	t.Run("answer before deadline", checkHumanEarlyAnswer)
	for _, rejected := range []bool{false, true} {
		t.Run(fmt.Sprintf("card waits for conclusion/%t", rejected), fixtureBubble(func(t *testing.T) { checkHumanCardConclusion(t, rejected) }))
	}
	t.Run("answer request storage fails", checkHumanAnswerRequestFailure)
	t.Run("reply completion storage fails", fixtureBubble(checkHumanReplyFailure))
	t.Run("reviewer has no human deadline", checkHumanReviewer)
	t.Run("missing request is a tool error", checkHumanNoRequest)
	t.Run("answer admission", checkHumanAdmission)
	t.Run("lane reports and record failure", checkHumanLaneReports)
	t.Run("input after join starts", checkHumanInputDuringJoin)
	t.Run("restored duration budget", checkHumanWaitBudget)
}

type answerClock struct {
	*testClock
	entered chan time.Duration
}

func (c answerClock) WithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	child, cancel := c.testClock.WithTimeout(ctx, d)
	if d > time.Minute && d <= 20*time.Minute {
		c.entered <- d
	}
	return child, cancel
}

func humanWaitFixture(t *testing.T) (*fixture, <-chan time.Duration) {
	f := newFixture(t, oneTask(), nil)
	entered := make(chan time.Duration, 10)
	f.e.deps.Clock = answerClock{f.clock, entered}
	seedHumanHistory(t, f)
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			if err := seedHumanQuestion(f, req.RunID); err != nil {
				return codex.Response{}, err
			}
			return response(toolCall("wait_answer", map[string]any{})), nil
		}
		requireText(t, requestText(req), "사람의 답", "human_answer")
		assertTaskInputBodies(t, req, "사람의 답")
		return writeSubmit("t1.txt", "answered"), nil
	})
	return f, entered
}

// The question producer is prepared separately; use its durable advisor result boundary.
func seedHumanQuestion(f *fixture, runID string) error {
	id, err := strconv.ParseInt(runID, 10, 64)
	if err != nil {
		return err
	}
	event, err := f.db.RecordDecisionQuestion(f.ctx, id, "human-question", "사람만 정할 수 있는 결정", "", 0, f.clock.Now())
	if err != nil {
		return err
	}
	source := event.Seq
	child, err := f.db.StartAdvisor(f.ctx, id, source, "question", event.Payload, f.clock.Now())
	if err != nil {
		return err
	}
	result, _ := json.Marshal(map[string]any{"request_id": source, "verdict": "human", "summary": "사람 판단", "instruction": "결정을 알려주세요", "reason": "사람 권한"})
	return f.db.FinishAdvisor(f.ctx, child.ID, "succeeded", "", string(result), f.clock.Now())
}

func humanAnswer(t *testing.T, f *fixture, task string) {
	wait, err := f.db.TaskAnswerWait(f.ctx, ref(f.task(task)))
	if err != nil || wait.ID == 0 {
		t.Fatal("missing wait", wait, err)
	}
	questions, err := f.db.HumanQuestions(f.ctx, ref(f.task(task)))
	if err != nil || len(questions) != 1 || questions[0].Seq != wait.ID {
		t.Fatal("wait does not name the target Task question", wait, questions, err)
	}
	if strings.HasPrefix(f.task(task).BlockedReason, "closed: ") {
		if err := f.db.Tell(f.ctx, ref(f.task(task)), "사람의 답", "human"); err != nil {
			t.Fatal(err)
		}
	} else {
		answerTaskInChat(t, f, task, "사람의 답")
	}
	inputs, err := f.db.TaskInputHistory(f.ctx, ref(f.task(task)))
	if err != nil || len(inputs) != 1 || inputs[0].Kind != "human_answer" {
		t.Fatal("answer was not linked to the waiting Task question", inputs, wait, err)
	}
	if questions, err := f.db.HumanQuestions(f.ctx, ref(f.task(task))); err != nil || len(questions) != 0 {
		t.Fatal("answered question remains visible", questions, err)
	}
	f.e.Wake()
}

func checkHumanExpiry(t *testing.T) { synctest.Test(t, bubblecheckHumanExpiry) }

func bubblecheckHumanExpiry(t *testing.T) {
	f, entered := humanWaitFixture(t)
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	checkHumanUnrelatedWrite(t, f)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	f.clock.advance(19 * time.Minute)
	f.tick()
	if f.task("T-1").Status != graph.Running || f.e.active[taskKey{"G-1", "T-1"}] != j {
		t.Fatal("released before deadline")
	}
	f.clock.advance(time.Minute)
	awaitAttempt(f, j)
	f.tick()
	if task := f.task("T-1"); task.Status != graph.Paused || task.PauseReason != graph.AnswerWait || task.Attempt != 1 {
		t.Fatal("expiry consumed attempt or failed to pause", task)
	}
	if len(runsAt(f.runs("T-1"), "capture")) != 0 || f.provider.count("T-1/implementer") != 1 {
		t.Fatal("expired wait submitted or reissued model request")
	}
	for i := 0; i < 3; i++ {
		f.tick()
	}
	if f.e.active[taskKey{"G-1", "T-1"}] != nil {
		t.Fatal("unanswered wait restarted")
	}
	humanAnswer(t, f, "T-1")
	f.done()
	if f.task("T-1").Attempt != 1 || len(runsAt(f.runs("T-1"), "prepare")) != 1 || f.provider.count("T-1/implementer") != 2 {
		t.Fatal("answer did not continue exactly once", f.runs("T-1"))
	}
}

func checkHumanEarlyAnswer(t *testing.T) { synctest.Test(t, bubblecheckHumanEarlyAnswer) }

func bubblecheckHumanEarlyAnswer(t *testing.T) {
	f, entered := humanWaitFixture(t)
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	humanAnswer(t, f, "T-1")
	f.done()
	if len(runsAt(f.runs("T-1"), "implement")) != 1 {
		t.Fatal("answer before deadline released slot", f.runs("T-1"))
	}
}

func checkHumanReviewer(t *testing.T) {
	for _, input := range []bool{false, true} {
		t.Run(fmt.Sprint(input), fixtureBubble(func(t *testing.T) { checkHumanReviewerCase(t, input) }))
	}
}

func checkHumanReviewerCase(t *testing.T, input bool) {
	f, a, spec, q := advisorFixture(t)
	request := advisorSource(t, f, a, "question", "検討")
	entered, release := make(chan struct{}), make(chan struct{})
	f.provider.set("T-1/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		select {
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		case <-release:
			return advisorReply(request.ID, "answer"), nil
		}
	})
	if _, err := q.request(f.ctx, request); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, f.waitCtx, entered)
	if input {
		if err := f.db.Tell(f.ctx, ref(a.task), "진행 중 지시", "human"); err != nil {
			t.Fatal(err)
		}
	}
	f.e.bindAnswerWait(&spec, a, q)
	done := make(chan error, 1)
	go func() {
		expired, _, err := spec.WaitAnswer(f.ctx)
		if expired {
			err = fmt.Errorf("reviewer wait used human deadline")
		}
		done <- err
	}()
	f.clock.advance(21 * time.Minute)
	wait, err := f.db.TaskAnswerWait(f.ctx, ref(a.task))
	if err != nil || wait.ID != 0 {
		t.Fatal("reviewer started human deadline", wait, err)
	}
	if !input {
		close(release)
	}
	if err := awaitSignal(t, f.waitCtx, done); err != nil {
		t.Fatal(err)
	}
	if input {
		close(release)
	}
}

func checkHumanNoRequest(t *testing.T) { synctest.Test(t, bubblecheckHumanNoRequest) }

func bubblecheckHumanNoRequest(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("wait_answer", map[string]any{})), nil
		}
		found := false
		for _, item := range req.Items {
			found = found || item.CallID == "wait_answer" && strings.Contains(item.Output, "tool_error: no outstanding answer request")
		}
		if !found {
			t.Error("missing request was not returned as a tool error")
		}
		return writeSubmit("t1.txt", "no request"), nil
	})
	f.done()
	if f.task("T-1").Attempt != 1 || len(runsAt(f.runs("T-1"), "implement")) != 1 {
		t.Fatal("invalid wait failed the attempt")
	}
}

func caseHumanWaitStop(t *testing.T) {
	for _, timing := range []string{"before expiry", "after expiry before collection", "after pause"} {
		t.Run(timing, fixtureBubble(func(t *testing.T) {
			f, entered := humanWaitFixture(t)
			waiting, release := make(chan struct{}, 1), make(chan struct{})
			if timing == "before expiry" {
				f.e.afterAnswerJoin = func() {
					select {
					case waiting <- struct{}{}:
					default:
					}
					select {
					case <-release:
					case <-f.ctx.Done():
					}
				}
			}
			f.tick()
			awaitSignal(t, f.waitCtx, entered)
			if timing == "before expiry" {
				awaitSignal(t, f.waitCtx, waiting)
			}
			j := f.e.active[taskKey{"G-1", "T-1"}]
			if timing != "before expiry" {
				f.clock.advance(20 * time.Minute)
				awaitAttempt(f, j)
			}
			if timing == "after pause" {
				f.tick()
			}
			selectExecution(t, f, "task", "stop", "G-1/T-1")
			humanAnswer(t, f, "T-1")
			if timing == "before expiry" {
				close(release)
				awaitAttempt(f, j)
				assertStoppedTaskInput(t, f, runsAt(f.runs("T-1"), "implement")[0].ID, "사람의 답", 1)
			}
			f.until(func() bool { return f.task("T-1").Status == graph.Paused })
			if task := f.task("T-1"); task.Status != graph.Paused || task.PauseReason != graph.UserStop || task.Attempt != 1 {
				t.Fatal("answer undid user stop", task)
			}
			if f.provider.count("T-1/implementer") != 1 {
				t.Fatal("answer bypassed deselection")
			}
		}))
	}
}

func caseHumanWaitRestart(t *testing.T) {
	for _, answered := range []bool{false, true} {
		t.Run(fmt.Sprint(answered), fixtureBubble(func(t *testing.T) { checkHumanWaitRestart(t, answered) }))
	}
}

func checkHumanWaitRestart(t *testing.T, answered bool) {
	f, entered := humanWaitFixture(t)
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	before, err := f.db.TaskAnswerWait(f.ctx, ref(f.task("T-1")))
	if err != nil {
		t.Fatal(err)
	}
	f.clock.advance(12 * time.Minute)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	j.cancel()
	awaitAttempt(f, j)
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	f.db, err = store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	f.deps.Store = f.db
	f.deps.Clock = answerClock{f.clock, make(chan time.Duration, 10)}
	f.e = New(f.deps)
	f.tick()
	clock := f.e.deps.Clock.(answerClock)
	if d := awaitSignal(t, f.waitCtx, clock.entered); d != 8*time.Minute {
		t.Fatal("restart extended deadline", d)
	}
	j = f.e.active[taskKey{"G-1", "T-1"}]
	if safe, err := f.e.canSwitchAttempt(f.ctx, j); err != nil || !safe {
		t.Fatal("durable wait prevented safe switch", safe, err)
	}
	if !answered {
		f.clock.advance(8 * time.Minute)
		awaitAttempt(f, j)
		f.tick()
		after, err := f.db.TaskAnswerWait(f.ctx, ref(f.task("T-1")))
		if err != nil || before != after || f.task("T-1").PauseReason != graph.AnswerWait || f.provider.count("T-1/implementer") != 1 {
			t.Fatal("restart lost wait or made a model request", before, after, err, f.task("T-1"))
		}
	}
	humanAnswer(t, f, "T-1")
	f.done()
	if f.task("T-1").Attempt != 1 || len(runsAt(f.runs("T-1"), "prepare")) != 1 {
		t.Fatal("restart discarded attempt")
	}
}

func checkHumanAdmission(t *testing.T) {
	for _, constraint := range []string{"priority", "slots", "touches", "dependency", "provider", "deselected", "closed"} {
		t.Run(constraint, fixtureBubble(func(t *testing.T) { checkHumanAdmissionCase(t, constraint) }))
	}
}

func checkHumanAdmissionCase(t *testing.T, constraint string) {
	f, entered := humanWaitFixture(t)
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	f.clock.advance(20 * time.Minute)
	awaitAttempt(f, f.e.active[taskKey{"G-1", "T-1"}])
	f.tick()
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "G-3", Title: "priority", Spec: "other"}, []graph.Task{{GoalID: "G-3", ID: "T-3", Title: "other", Spec: "other", Status: graph.ReadyStatus, Touches: []string{"t3.txt"}}}, nil); err != nil {
		t.Fatal(err)
	}
	scopeSQL(t, f, "UPDATE goals SET priority=1 WHERE id='G-3'")
	f.e.deps.Limits.MaxParallelTasks = 1
	prepareHumanConstraint(t, f, constraint)
	humanAnswer(t, f, "T-1")
	if constraint == "provider" {
		// A successful chat response clears outage backoff; admission needs a current outage.
		prepareHumanConstraint(t, f, constraint)
	}
	checkHumanDispatch(t, f, constraint)
}

func prepareHumanConstraint(t *testing.T, f *fixture, constraint string) {
	if constraint == "deselected" {
		selectExecution(t, f, "task", "stop", "G-1/T-1")
	}
	if constraint == "closed" {
		f.transition("T-1", graph.Event{Kind: graph.Close, Reason: "closed by operator"})
	}
	if constraint == "provider" {
		f.e.startAfter = f.clock.Now().Add(time.Hour)
	}
	if constraint == "dependency" {
		scopeSQL(t, f, "INSERT INTO task_edges(goal_id,from_goal,from_task,to_task) VALUES('G-1','G-3','T-3','T-1')")
	}
	if constraint == "touches" || constraint == "slots" {
		if constraint == "touches" {
			f.e.deps.Limits.MaxParallelTasks = 2
			scopeSQL(t, f, `UPDATE tasks SET touches='["t1.txt"]' WHERE goal_id='G-3'`)
		}
		otherEntered := make(chan struct{})
		f.provider.set("T-3/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
			close(otherEntered)
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		})
		f.tick()
		awaitSignal(t, f.waitCtx, otherEntered)
	}
}

func checkHumanDispatch(t *testing.T, f *fixture, constraint string) {
	if constraint == "priority" {
		// Hold the admitted request so repeated ticks cannot hide duplicate dispatch.
		f.provider.set("T-1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
			requireText(t, requestText(req), "사람의 답")
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		})
	}
	f.tick()
	if constraint == "priority" {
		j := f.e.active[taskKey{"G-1", "T-1"}]
		if j == nil || f.e.active[taskKey{"G-3", "T-3"}] != nil {
			t.Fatal("ordinary priority displaced answer")
		}
		for i := 0; i < 3; i++ {
			f.tick()
		}
		if f.e.active[taskKey{"G-1", "T-1"}] != j {
			t.Fatal("duplicate dispatch")
		}
	} else if f.e.active[taskKey{"G-1", "T-1"}] != nil {
		t.Fatal("answer bypassed", constraint)
	}
	if constraint != "priority" && !strings.HasPrefix(constraint, "closed") && f.task("T-1").Status != graph.Paused {
		t.Fatal("blocked answer lost paused state", f.task("T-1"))
	}
}
