package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkHumanLaneReports(t *testing.T) {
	for _, mode := range []string{"submitted", "failed", "record failure"} {
		t.Run(mode, func(t *testing.T) { checkHumanLaneReport(t, mode) })
	}
}

func checkHumanLaneReport(t *testing.T, mode string) {
	f, entered := humanWaitFixture(t)
	if mode == "record failure" {
		prepareAttemptChoices(t, f)
		scopeSQL(t, f, `CREATE TRIGGER reject_lane_finish BEFORE UPDATE OF status ON runs
 WHEN OLD.parent_run IS NOT NULL AND OLD.stage='implement'
 BEGIN SELECT RAISE(ABORT,'lane finish failed'); END`)
	}
	parentStep := 0
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if laneRequestIndex(req) > 0 {
			if mode == "failed" {
				return codex.Response{}, codex.ErrProviderUnavailable
			}
			return response(toolCall("submit", map[string]any{"summary": "unique lane report", "tests_run": []string{}})), nil
		}
		parentStep++
		switch parentStep {
		case 1:
			if err := seedHumanQuestion(f, req.RunID); err != nil {
				return codex.Response{}, err
			}
			return response(toolCall("delegate", map[string]any{"lanes": []agent.Lane{{Paths: []string{"left.txt"}, Brief: "report the result"}}}), toolCall("wait_answer", map[string]any{})), nil
		case 2:
			want := "unique lane report"
			if mode == "failed" {
				want = "failed: provider_unavailable"
			}
			if strings.Count(laneRequestText(req), want) != 1 {
				t.Error("wait lost or duplicated the lane report", laneRequestText(req))
			}
			return response(toolCall("wait_answer", map[string]any{})), nil
		default:
			return writeSubmit("t1.txt", "answered after lane report"), nil
		}
	})
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"g1", "t1"}]
	if mode != "record failure" {
		humanAnswer(t, f, "t1")
		f.done()
		if parentStep != 3 || len(runsAt(f.runs("t1"), "implement")) != 1 {
			t.Fatal("lane report disappeared at later submit", parentStep)
		}
		return
	}
	f.clock.advance(20 * time.Minute)
	out := awaitSignal(t, f.waitCtx, j.done)
	j.done <- out
	if out.event.Kind != graph.AttemptFailed || out.event.Failure != graph.InternalError {
		t.Fatal("record failure became normal answer wait", out)
	}
	parent := runsAt(f.runs("t1"), "implement")[0]
	if parent.Failure != graph.InternalError || !strings.Contains(parent.Result, "lane finish failed") {
		t.Fatal("parent lost child record failure", parent)
	}
	children := laneRows(t, f, parent.ID)
	openLane := false
	for _, child := range children {
		openLane = openLane || child.Stage == "implement" && child.Status == "running"
	}
	if !openLane || f.task("t1").Status == graph.Paused {
		t.Fatal("fixture did not leave an unclosed child or hid its failure", children)
	}
}

func checkHumanInputDuringJoin(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		name := "selected"
		if stopped {
			name = "stopped"
		}
		t.Run(name, func(t *testing.T) { checkHumanJoinInput(t, stopped) })
	}
}

func assertStoppedJoin(t *testing.T, f *fixture, run int64, done <-chan error, progressed <-chan struct{}) {
	var err error
	select {
	case err = <-done:
	case <-progressed:
		t.Fatal("stopped child wait reached the next provider request")
	case <-f.waitCtx.Done():
		t.Fatal("stopped child wait did not return")
	}
	var runErr *agent.RunError
	if !errors.As(err, &runErr) || runErr.Failure != "interrupted" || !errors.Is(err, store.ErrTaskInputStopped) {
		t.Fatal("stopped parent continued after child wait", err)
	}
	assertStoppedTaskInput(t, f, run, "late tell after join began", 1)
	if f.provider.count("t1/implementer") != 1 {
		t.Fatal("stop during child wait sent another request")
	}
}

func checkHumanJoinInput(t *testing.T, stopped bool) {
	f, a, spec, q := advisorFixture(t)
	scopeSQL(t, f, "UPDATE run_control SET task_inputs_active=1 WHERE id=1")
	request := advisorSource(t, f, a, "question", "slow reviewer")
	release, entered, progressed := make(chan struct{}), make(chan struct{}), make(chan struct{})
	f.provider.set("t1/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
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
	waiting := make(chan struct{}, 1)
	f.e.afterAnswerJoin = func() {
		select {
		case waiting <- struct{}{}:
		default:
		}
	}
	f.e.bindAnswerWait(&spec, a, q)
	spec.CheckSubmit, spec.SubmitNotice = nil, nil
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("wait_answer", map[string]any{})), nil
		}
		if n == 1 {
			requireText(t, requestText(req), "late tell after join began")
			close(progressed)
		}
		return response(laneTerminal("submit")), nil
	})
	done := make(chan error, 1)
	go func() { _, err := agent.Run(f.ctx, spec); done <- err }()
	awaitSignal(t, f.waitCtx, waiting)
	if stopped {
		selectExecution(t, f, "task", "stop", "g1/t1")
	}
	if err := f.db.Tell(f.ctx, ref(a.task), "late tell after join began", "human"); err != nil {
		t.Fatal(err)
	}
	f.e.Wake()
	if stopped {
		assertStoppedJoin(t, f, a.runID, done, progressed)
		close(release)
		return
	}
	awaitSignal(t, f.waitCtx, progressed)
	select {
	case <-q.jobs[0].done:
		t.Fatal("input cancelled the unfinished reviewer")
	default:
	}
	close(release)
	if err := awaitSignal(t, f.waitCtx, done); err != nil {
		t.Fatal(err)
	}
	if rows := laneRows(t, f, a.runID); len(rows) != 1 || rows[0].Status != "succeeded" {
		t.Fatal("reviewer ownership lost after input", rows)
	}
}
