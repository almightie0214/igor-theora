package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestTaskQuestionPost(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Run("posted question protects normal PC input", checkPostedTaskContext)
	t.Run("settings failure leaves canonical question for reset", checkTaskQuestionPending)
	t.Run("prior unanswered original", checkPriorTaskQuestion)
	t.Run("cancel during initial settings", checkTaskQuestionCancel)
}

func newTaskPost(t *testing.T) (*fixture, int64, *attemptState, agent.Spec) {
	f, chat, parent := newTaskContext(t)
	designOK(t, f.db.SetDesignChatModel(f.ctx, chat, taskContextModel, f.clock.Now()))
	executionSQL(t, f, `UPDATE tasks SET status='running',pause_reason='',execution_selected=1 WHERE goal_id='g1' AND id='t1'`)
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Judge only the supplied question. ", 150))
	f.write(".theora/roles/advisor/tools.md", "Read only; end with submit_advice.")
	a := f.e.newAttempt(f.task("t1"), nil)
	a.runID, a.round, a.stage, a.base = parent, 1, "implement", f.base
	a.worktree, a.branch = f.e.taskTree(a.task, 1)
	var spec agent.Spec
	q := f.e.bindAdvisors(&spec, a)
	t.Cleanup(q.close)
	return f, chat, a, spec
}

func postTaskReply(request int64) codex.Response {
	return response(toolCall("submit_advice", map[string]any{
		"request_id": request, "verdict": "human", "category": "outcome",
		"need": "QUESTION-RAW 외부 요청", "reason": "사람이 결과를 정한다", "recommendation": "완료라고 답한다",
	}))
}

func checkPostedTaskContext(t *testing.T) {
	f, chat, a, spec := newTaskPost(t)
	request := advisorSource(t, f, a, "question", "사람 결과 선택")
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("submit_advice", map[string]any{"request_id": request.ID, "verdict": "human", "category": "technical", "need": "bad", "reason": "bad", "recommendation": "bad"})), nil
		}
		if !strings.Contains(briefJSON(req.Items), "tool_error") {
			t.Error("invalid result did not continue in the same child")
		}
		return postTaskReply(request.ID), nil
	})
	_, err := spec.RequestAdvice(f.ctx, request)
	designOK(t, err)
	notice, err := spec.Join(f.ctx)
	designOK(t, err)
	questions, err := f.db.HumanQuestions(f.ctx, ref(a.task))
	designOK(t, err)
	if len(questions) != 1 || len(laneRows(t, f, a.runID)) != 1 {
		t.Fatal("rejection created a question or another child", questions)
	}
	requireText(t, notice, fmt.Sprintf("질문 seq %d", questions[0].Seq), fmt.Sprintf("대화 %d", chat))
	room, turns, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	if len(turns) != 1 || turns[0].RunID != 0 || turns[0].Kind != "task_question" || room.Running {
		t.Fatal("posting dispatched a designer", room, turns)
	}
	state, err := f.db.TaskExecution(f.ctx, ref(a.task))
	designOK(t, err)
	if task := f.task("t1"); task.Status != graph.Running || task.PauseReason != "" || !state.Selected {
		t.Fatal("posting changed task stop or selection", task, state)
	}
	executionSQL(t, f, `UPDATE tasks SET status='paused',pause_reason='user_stop',execution_selected=0 WHERE goal_id='g1' AND id='t1'`)
	turn := queueDesign(t, f, chat, taskContextUser)
	req := runTaskContextActions(t, f, turn)
	requireText(t, requestText(req), fmt.Sprintf("다른 agent 자료 · Task g1/t1 · 질문 seq %d", questions[0].Seq), turns[0].Answer)
	assertTaskContextTaint(t, f, readDesignTurn(t, f, turn), "task_question")
}

func checkTaskQuestionPending(t *testing.T) {
	f, chat, a, spec := newTaskPost(t)
	f.e.deps.TaskChatDefaults = func(context.Context) (string, string, error) {
		return "", "", errors.New("assistant settings unreadable")
	}
	request := advisorSource(t, f, a, "question", "keep question after settings error")
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return postTaskReply(request.ID), nil
	})
	_, err := spec.RequestAdvice(f.ctx, request)
	designOK(t, err)
	if _, err := spec.Join(f.ctx); err == nil {
		t.Fatal("settings error was reported as linked")
	}
	questions, err := f.db.HumanQuestions(f.ctx, ref(a.task))
	designOK(t, err)
	_, turns, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	if len(questions) != 1 || len(turns) != 0 {
		t.Fatal("canonical question was lost or display claimed success", questions, turns)
	}
	f.e.deps.TaskChatDefaults = func(context.Context) (string, string, error) { return "", "sandbox", nil }
	executionSQL(t, f, `UPDATE tasks SET status='paused',pause_reason='user_stop',execution_selected=0 WHERE goal_id='g1' AND id='t1'`)
	designOK(t, f.e.Reset(f.ctx))
	room, turns, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	if len(turns) != 1 || turns[0].TaskQuestionSeq != questions[0].Seq || room.Model != taskContextModel {
		t.Fatal("reset did not complete link or overwrote existing choice", room, turns)
	}
	if f.provider.count("t1/reviewer") != 1 {
		t.Fatal("reset rejudged confirmed result")
	}
}

func checkTaskQuestionCancel(t *testing.T) {
	f, chat, a, spec := newTaskPost(t)
	entered := make(chan struct{})
	f.e.deps.TaskChatDefaults = func(ctx context.Context) (string, string, error) {
		close(entered)
		<-ctx.Done()
		return "", "", ctx.Err()
	}
	request := advisorSource(t, f, a, "question", "cancel before posting")
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return postTaskReply(request.ID), nil
	})
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	_, err := spec.RequestAdvice(ctx, request)
	designOK(t, err)
	awaitSignal(t, f.waitCtx, entered)
	cancel()
	_, err = spec.Join(f.ctx)
	designOK(t, err)
	questions, err := f.db.HumanQuestions(f.ctx, ref(a.task))
	designOK(t, err)
	_, turns, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	children := laneRows(t, f, a.runID)
	if len(questions) != 0 || len(turns) != 0 || len(children) != 1 || children[0].Status != "interrupted" {
		t.Fatal("cancellation posted a question or left the child open", questions, turns, children)
	}
}

func checkPriorTaskQuestion(t *testing.T) {
	f, chat, a, _ := newTaskPost(t)
	request := advisorSource(t, f, a, "question", "old request")
	child, err := f.db.StartAdvisor(f.ctx, a.runID, request.ID, request.Kind, request.Body, f.clock.Now())
	designOK(t, err)
	value := agent.Advice{RequestID: request.ID, Verdict: "human", Summary: strings.Repeat("原文", 140) + "\nnext", Reason: "old reason", Instruction: "old instruction"}
	raw, err := json.Marshal(value)
	designOK(t, err)
	designOK(t, f.db.FinishAdvisor(f.ctx, child.ID, "succeeded", "", string(raw), store.Usage{}, f.clock.Now()))
	questions, err := f.db.HumanQuestions(f.ctx, ref(a.task))
	designOK(t, err)
	executionSQL(t, f, `UPDATE tasks SET status='paused',pause_reason='user_stop',execution_selected=0 WHERE goal_id='g1' AND id='t1'`)
	designOK(t, f.e.Reset(f.ctx))
	_, turns, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	if len(questions) != 1 || len(turns) != 1 || turns[0].TaskQuestionSeq != questions[0].Seq || turns[0].Answer != priorTaskQuestion(value) || !turns[0].CreatedAt.Equal(questions[0].At) {
		t.Fatal("old question changed identity, time or original text", questions, turns)
	}
}
