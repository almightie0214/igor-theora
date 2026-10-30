package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestAdvisorFlow(t *testing.T) {
	t.Run("producer bit", checkAdvisorProducerBit)
	t.Run("question continues and delayed answer", checkAdvisorQuestionFlow)
	t.Run("redirect response and independent review", checkAdvisorRedirectFlow)
	t.Run("failed judgment reaches final review", checkAdvisorFailureHistory)
	t.Run("source committed before request", checkAdvisorSourceGap)
	t.Run("submit waits for human", checkAdvisorHumanSubmit)
	t.Run("lane decision joins before parent", checkAdvisorLaneFlow)
	t.Run("parent execution lifetime", checkAdvisorLifetime)
	t.Run("comparison continuation", checkAdvisorCompareContinuation)
}

func flowFixture(t *testing.T) *fixture {
	f := newFixture(t, oneTask(), nil)
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Judge only the recorded request and original task. ", 110))
	f.write(".theora/roles/advisor/tools.md", "Read only; end with submit_advice.")
	return f
}

func flowRequestID(req codex.Request) int64 {
	id, _ := strconv.ParseInt(packetValue(req.Items[0].Text, "Request ID: "), 10, 64)
	return id
}

func flowDecision(choice string) codex.Item {
	item := toolCall("record_decision", map[string]any{"situation": "원래 작업의 소유 경계", "choice": choice, "reason": "원래 요청과 일치하는 이유"})
	item.CallID = choice
	return item
}

func checkAdvisorProducerBit(t *testing.T) {
	for _, active := range []int{0, 1} {
		t.Run(fmt.Sprint(active), func(t *testing.T) {
			f := flowFixture(t)
			scopeSQL(t, f, fmt.Sprintf("UPDATE run_control SET task_inputs_active=%d WHERE id=1", active))
			f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				return advisorReply(flowRequestID(req), "ok"), nil
			})
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				hasQuestion := false
				for _, tool := range req.Tools {
					hasQuestion = hasQuestion || tool.Name == "ask_reviewer"
				}
				if hasQuestion != (active == 1) {
					t.Error("wrong question producer for activation bit")
				}
				if n == 0 {
					return response(flowDecision("선택")), nil
				}
				return writeSubmit("t1.txt", "implemented"), nil
			})
			a := laneAttempt(t, f)
			if err := f.e.implement(f.ctx, a); err != nil {
				t.Fatal(err)
			}
			children := laneRows(t, f, a.runID)
			if len(children) != active {
				t.Fatalf("children %+v", children)
			}
			decisions, err := f.db.Decisions(f.ctx, ref(a.task))
			if err != nil || len(decisions) != 1 {
				t.Fatal(decisions, err)
			}
			if active == 1 && !strings.Contains(children[0].Result, fmt.Sprintf(`"request_id":%d`, decisions[0].Seq)) {
				t.Fatal("D seq not used as request identity")
			}
		})
	}
}

func checkAdvisorQuestionFlow(t *testing.T) {
	f := flowFixture(t)
	scopeSQL(t, f, "UPDATE run_control SET task_inputs_active=1 WHERE id=1")
	seedHumanHistory(t, f)
	if err := f.db.Tell(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"}, "첫 실행 전 방향 지시 원문", "human"); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "첫 실행 전 방향 지시 원문")
		close(entered)
		select {
		case <-release:
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
		return advisorReply(flowRequestID(req), "answer"), nil
	})
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return response(toolCall("ask_reviewer", map[string]any{"question": "구현 질문 원문", "context": "다른 작업은 계속할 수 있다"})), nil
		case 1:
			select {
			case <-entered:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
			return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "답 전에 진행"})), nil
		case 2:
			data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a1", "t1.txt"))
			if err != nil || string(data) != "답 전에 진행" {
				t.Errorf("parent did not work before answer: %s %v", data, err)
			}
			close(release)
			return response(toolCall("wait_answer", map[string]any{})), nil
		default:
			requireText(t, requestText(req), "advisor_answer", "소유 writer에서 처리한다")
			if strings.Count(requestText(req), "# Task input ") != 2 {
				t.Error("initial direction and advisor answer must each occur once")
			}
			return response(laneTerminal("submit")), nil
		}
	})
	a := laneAttempt(t, f)
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.reviewDecisions(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	requireText(t, a.packet.Decisions, "구현 질문 원문", "다른 작업은 계속할 수 있다", `"verdict":"answer"`, "첫 실행 전 방향 지시 원문")
}

func checkAdvisorRedirectFlow(t *testing.T) {
	f := flowFixture(t)
	scopeSQL(t, f, "UPDATE run_control SET task_inputs_active=1 WHERE id=1")
	seedHumanHistory(t, f)
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if id := flowRequestID(req); id != 0 {
			verdict := "redirect"
			if strings.Contains(req.Items[0].Text, "지시를 거절하는 근거") {
				verdict = "ok"
			}
			return advisorReply(id, verdict), nil
		}
		requireText(t, requestText(req), "# Advisor history", `"verdict":"redirect"`, "소유 writer에서 처리한다", "지시를 거절하는 근거")
		return passReview(), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(flowDecision("원래 방향")), nil
		}
		declined := false
		for _, item := range req.Items {
			declined = declined || strings.Contains(item.Arguments, "지시를 거절하는 근거")
		}
		if !declined && strings.Contains(requestText(req), "# Task input") {
			requireText(t, requestText(req), "redirect", "소유 writer에서 처리한다")
			if strings.Count(requestText(req), "# Task input ") != 1 {
				t.Error("redirect was duplicated or mixed with unrelated inputs")
			}
			return response(flowDecision("지시를 거절하는 근거")), nil
		}
		return writeSubmit("t1.txt", "원래 방향 유지"), nil
	})
	f.done()
	if len(runsAt(f.runs("t1"), "review")) != 1 {
		t.Fatal("advisor became a review finding")
	}
}

func checkAdvisorFailureHistory(t *testing.T) {
	f := flowFixture(t)
	scopeSQL(t, f, "UPDATE run_control SET task_inputs_active=1 WHERE id=1")
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return codex.Response{}, codex.ErrProviderUnavailable
	})
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("ask_reviewer", map[string]any{"question": "실패한 질문 원문"})), nil
		}
		return writeSubmit("t1.txt", "오류를 확인하고 제출"), nil
	})
	a := laneAttempt(t, f)
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.reviewDecisions(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	requireText(t, a.packet.Decisions, "실패한 질문 원문", `"error"`, "provider_unavailable", "/ failed")
}

func checkAdvisorSourceGap(t *testing.T) {
	f := flowFixture(t)
	scopeSQL(t, f, "UPDATE run_control SET task_inputs_active=1 WHERE id=1")
	a := laneAttempt(t, f)
	scopeSQL(t, f, "CREATE TRIGGER stop_advisor BEFORE INSERT ON runs WHEN NEW.stage='advisor' BEGIN SELECT RAISE(ABORT,'request interrupted'); END")
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(flowDecision("중단")), nil
	})
	if err := f.e.implement(f.ctx, a); err == nil {
		t.Fatal("request failure reported as successful decision")
	}
	decisions, err := f.db.Decisions(f.ctx, ref(a.task))
	if err != nil || len(decisions) != 1 || len(laneRows(t, f, a.runID)) != 0 {
		t.Fatal("wrong interruption boundary", decisions, err)
	}
	scopeSQL(t, f, "DROP TRIGGER stop_advisor")
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if id := flowRequestID(req); id != 0 {
			return advisorReply(id, "redirect"), nil
		}
		return passReview(), nil
	})
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	if children := laneRows(t, f, a.runID); len(children) != 0 || f.provider.count("t1/reviewer") != 0 {
		t.Fatal("reset executed a parentless request", children)
	}
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("t1.txt", "재진입 뒤 판단 합류"), nil
	})
	f.done()
	children := laneRows(t, f, a.runID)
	if len(children) != 1 || children[0].Status != "succeeded" {
		t.Fatal("parent did not complete missing request", children)
	}
	inputs, err := f.db.TaskInputHistory(f.ctx, ref(a.task))
	if err != nil || len(inputs) != 1 || f.provider.count("t1/reviewer") != 2 {
		t.Fatal("source/result duplicated", inputs, err)
	}
}

func checkAdvisorHumanSubmit(t *testing.T) {
	f := flowFixture(t)
	scopeSQL(t, f, "UPDATE run_control SET task_inputs_active=1 WHERE id=1")
	entered := make(chan time.Duration, 10)
	f.e.deps.Clock = answerClock{f.clock, entered}
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return advisorReply(flowRequestID(req), "human"), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("ask_reviewer", map[string]any{"question": "사용자 결과 선택"})), nil
		}
		return response(laneTerminal("submit")), nil
	})
	f.tick()
	if d := awaitSignal(t, f.waitCtx, entered); d != 20*time.Minute {
		t.Fatal(d)
	}
	job := f.e.active[taskKey{"g1", "t1"}]
	f.clock.advance(20 * time.Minute)
	awaitAttempt(f, job)
	f.tick()
	if task := f.task("t1"); task.Status != graph.Paused || task.PauseReason != graph.AnswerWait {
		t.Fatal("submit bypassed human wait", task)
	}
	if len(runsAt(f.runs("t1"), "capture")) != 0 {
		t.Fatal("unanswered submit was captured")
	}
}

func checkAdvisorLaneFlow(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) { checkAdvisorLaneRow(t, fail) })
	}
}

func checkAdvisorLaneRow(t *testing.T, fail bool) {
	f := flowFixture(t)
	if fail {
		scopeSQL(t, f, "CREATE TRIGGER fail_advisor_finish BEFORE UPDATE ON runs WHEN OLD.stage='advisor' BEGIN SELECT RAISE(ABORT,'advisor finish failed'); END")
	}
	scopeSQL(t, f, "UPDATE run_control SET task_inputs_active=1 WHERE id=1")
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return advisorReply(flowRequestID(req), "redirect"), nil
	})
	laneCalls := 0
	parentSaw := false
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if laneRequestIndex(req) != 0 {
			laneCalls++
			if laneCalls == 1 {
				return response(flowDecision("lane 선택")), nil
			}
			return response(laneTerminal("submit")), nil
		}
		if n == 0 {
			return response(toolCall("delegate", map[string]any{"lanes": []agent.Lane{{Paths: []string{"left.txt"}, Brief: "결정 후 부모에게 보고"}}})), nil
		}
		if strings.Contains(requestText(req), "# Task input") {
			parentSaw = true
			requireText(t, requestText(req), "lane run", "decision D", "redirect")
		}
		return writeSubmit("t1.txt", "부모 합류"), nil
	})
	a := laneAttempt(t, f)
	err := f.e.implement(f.ctx, a)
	if fail {
		if err == nil || failure(err) != graph.InternalError || !strings.Contains(err.Error(), "advisor finish failed") {
			t.Fatal("lane advisor record error lost at parent", err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	children := laneRows(t, f, a.runID)
	if len(children) != 1 || children[0].Status != "succeeded" {
		t.Fatal(children)
	}
	if !parentSaw {
		t.Fatal("lane direction did not reach parent request")
	}
	judgments := laneRows(t, f, children[0].ID)
	if len(judgments) != 1 || judgments[0].Status != "succeeded" {
		t.Fatal(judgments)
	}
	if err := f.e.reviewDecisions(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	requireText(t, a.packet.Decisions, "lane 선택", fmt.Sprintf("parent %d", children[0].ID), `"verdict":"redirect"`)
}
