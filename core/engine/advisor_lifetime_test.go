package engine

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func checkAdvisorLifetime(t *testing.T) {
	for _, source := range []string{"question", "decision", "lane"} {
		for _, mode := range []string{"stop start", "unselected reset", "provider reentry"} {
			t.Run(source+"/"+mode, func(t *testing.T) { checkAdvisorLifetimeRow(t, source, mode) })
		}
	}
}

type adviceLifetime struct {
	first, next, parentReady chan struct{}
	release                  chan struct{}
	root                     chan int64
}

func checkAdvisorLifetimeRow(t *testing.T, source, mode string) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, nil)
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Judge the recorded source. ", 180))
	f.write(".theora/roles/advisor/tools.md", "End with submit_advice.")
	scopeSQL(t, f, "UPDATE run_control SET task_inputs_active=1 WHERE id=1")
	signals := adviceLifetime{first: make(chan struct{}), next: make(chan struct{}), parentReady: make(chan struct{}), release: make(chan struct{}), root: make(chan int64, 1)}
	installLifetimeScripts(f, source, mode, signals)
	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "g1/t1")
	f.tick()
	original := awaitSignal(t, f.waitCtx, signals.root)
	awaitSignal(t, f.waitCtx, signals.parentReady)
	job := f.e.active[taskKey{"g1", "t1"}]
	if mode == "provider reentry" {
		awaitAttempt(f, job)
		f.until(func() bool { return f.task("t1").Status == graph.ReadyStatus })
		f.clock.advance(time.Minute)
	} else {
		selectExecution(t, f, "task", "stop", "g1/t1")
		f.tick()
		awaitAttempt(f, job)
		f.until(func() bool { return f.task("t1").Status == graph.Paused })
		if mode == "unselected reset" {
			checkUnselectedAdvisorReset(t, f)
		}
		selectExecution(t, f, "task", "start", "g1/t1")
	}
	f.tick()
	awaitSignal(t, f.waitCtx, signals.next)
	selectExecution(t, f, "task", "start", "g1/t2")
	f.until(func() bool { return f.task("t2").Status == graph.Done })
	if f.task("t1").Status != graph.Running {
		t.Fatal("parent submitted before restored advice finished")
	}
	close(signals.release)
	f.until(func() bool { return f.task("t1").Status == graph.Done || f.task("t1").Status == graph.Blocked })
	if task := f.task("t1"); task.Status != graph.Done {
		t.Fatalf("parent failed after restored advice: %+v; logs=%s", task, f.log.String())
	}
	parent := original
	if source == "lane" {
		for _, child := range laneRows(t, f, original) {
			if child.Stage == "implement" {
				parent = child.ID
			}
		}
	}
	children := laneRows(t, f, parent)
	if len(children) != 2 || children[0].Status != "interrupted" || children[1].Status != "succeeded" {
		t.Fatal("durable source did not follow its parent lifetime", children)
	}
	inputs, err := f.db.TaskInputHistory(f.ctx, ref(f.task("t1")))
	if err != nil || len(inputs) != 1 || f.task("t1").Attempt != 1 {
		t.Fatal("lost or duplicated source result", inputs, err)
	}
}

func checkUnselectedAdvisorReset(t *testing.T, f *fixture) {
	before := f.provider.count("t1/reviewer")
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.tick()
	if f.provider.count("t1/reviewer") != before || len(f.e.active) != 0 || f.task("t1").Status != graph.Paused {
		t.Fatal("unselected reset dispatched advice or parent")
	}
}

func installLifetimeScripts(f *fixture, source, mode string, signals adviceLifetime) {
	f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		id := flowRequestID(req)
		if id == 0 {
			return passReview(), nil
		}
		execution, err := f.db.TaskExecution(ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
		if err != nil {
			return codex.Response{}, err
		}
		if !execution.Selected {
			return codex.Response{}, fmt.Errorf("unselected advisor executed")
		}
		if n == 0 {
			close(signals.first)
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		close(signals.next)
		select {
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		case <-signals.release:
		}
		verdict := "redirect"
		if source == "question" {
			verdict = "answer"
		}
		return advisorReply(id, verdict), nil
	})
	firstRun := ""
	parentSteps, laneSteps := 0, 0
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		if laneRequestIndex(req) != 0 {
			laneSteps++
			if laneSteps == 1 {
				return response(flowDecision("lane 미확정 결정")), nil
			}
			return response(laneTerminal("submit")), nil
		}
		if firstRun == "" {
			firstRun = req.RunID
			id, _ := strconv.ParseInt(firstRun, 10, 64)
			signals.root <- id
		}
		if req.RunID == firstRun {
			parentSteps++
			if parentSteps == 1 {
				return initialLifetimeCall(source), nil
			}
			select {
			case <-signals.first:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
			close(signals.parentReady)
			if mode == "provider reentry" {
				return codex.Response{}, codex.ErrProviderUnavailable
			}
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		if source == "question" && !strings.Contains(requestText(req), "# Task input") {
			return response(toolCall("wait_answer", map[string]any{})), nil
		}
		return writeSubmit("t1.txt", "복원한 답을 합류하고 제출"), nil
	})
}

func initialLifetimeCall(source string) codex.Response {
	switch source {
	case "question":
		return response(toolCall("ask_reviewer", map[string]any{"question": "중단 뒤에도 같은 질문"}))
	case "lane":
		return response(toolCall("delegate", map[string]any{"lanes": []agent.Lane{{Paths: []string{"left.txt"}, Brief: "결정을 기록하고 제출"}}}))
	default:
		return response(flowDecision("미확정 결정"))
	}
}
