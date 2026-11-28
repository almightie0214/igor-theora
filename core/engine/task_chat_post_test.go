package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestTaskQuestionPost(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Run("posted question protects normal PC input", checkPostedTaskContext)
	t.Run("one Goal room for two Tasks", fixtureBubble(checkGoalRoomQuestionFlow))
	t.Run("settings failure leaves canonical question for reset", checkTaskQuestionPending)
	t.Run("prior unanswered original", checkPriorTaskQuestion)
	t.Run("cancel during initial settings", checkTaskQuestionCancel)
	for _, change := range []string{"answer", "close"} {
		t.Run("reset after concurrent "+change, fixtureBubble(func(t *testing.T) { checkTaskQuestionResetChange(t, change) }))
	}
	for _, overflow := range []bool{false, true} {
		t.Run(fmt.Sprintf("submission language overflow=%t", overflow), fixtureBubble(func(t *testing.T) { checkTaskQuestionLanguage(t, home, overflow) }))
	}
}

func newTaskPost(t *testing.T) (*fixture, int64, *attemptState, agent.Spec) {
	f, chat, parent := newTaskContext(t)
	designOK(t, f.db.SetDesignChatModel(f.ctx, chat, taskContextModel, f.clock.Now()))
	executionSQL(t, f, `UPDATE tasks SET status='running',pause_reason='',execution_selected=1 WHERE goal_id='G-1' AND id='T-1'`)
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Judge only the supplied question. ", 150))
	f.write(".theora/roles/advisor/tools.md", "Read only; end with submit_advice.")
	a := f.e.newAttempt(f.task("T-1"), nil)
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

func checkPostedTaskContext(t *testing.T) { synctest.Test(t, bubblecheckPostedTaskContext) }

func bubblecheckPostedTaskContext(t *testing.T) {
	f, chat, a, spec := newTaskPost(t)
	request := advisorSource(t, f, a, "question", "사람 결과 선택")
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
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
	requireText(t, notice, fmt.Sprintf("질문 seq %d", questions[0].Seq), fmt.Sprintf("Goal 대화 %d에 게시했다", chat))
	room, turns, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	if len(turns) != 1 || turns[0].RunID != 0 || turns[0].Kind != "task_question" || room.Running {
		t.Fatal("posting dispatched a designer", room, turns)
	}
	state, err := f.db.TaskExecution(f.ctx, ref(a.task))
	designOK(t, err)
	if task := f.task("T-1"); task.Status != graph.Running || task.PauseReason != "" || !state.Selected {
		t.Fatal("posting changed task stop or selection", task, state)
	}
	executionSQL(t, f, `UPDATE tasks SET status='paused',pause_reason='user_stop',execution_selected=0 WHERE goal_id='G-1' AND id='T-1'`)
	turn := queueDesign(t, f, chat, taskContextUser)
	req := runTaskContextActions(t, f, turn)
	requireText(t, requestText(req), fmt.Sprintf("다른 agent 자료 · Task G-1/T-1 · 질문 seq %d", questions[0].Seq), turns[0].Answer)
	assertTaskContextTaint(t, f, readDesignTurn(t, f, turn), "task_question")
}

func checkTaskQuestionPending(t *testing.T) { synctest.Test(t, bubblecheckTaskQuestionPending) }

func bubblecheckTaskQuestionPending(t *testing.T) {
	f, chat, a, spec := newTaskPost(t)
	f.e.deps.TaskChatDefaults = func(context.Context) (string, string, error) {
		return "", "", errors.New("assistant settings unreadable")
	}
	request := advisorSource(t, f, a, "question", "keep question after settings error")
	f.provider.set("T-1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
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
	executionSQL(t, f, `UPDATE tasks SET status='paused',pause_reason='user_stop',execution_selected=0 WHERE goal_id='G-1' AND id='T-1'`)
	designOK(t, f.e.Reset(f.ctx))
	room, turns, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	if len(turns) != 1 || turns[0].TaskQuestionSeq != questions[0].Seq || room.Model != taskContextModel {
		t.Fatal("reset did not complete link or overwrote existing choice", room, turns)
	}
	if f.provider.count("T-1/reviewer") != 1 {
		t.Fatal("reset rejudged confirmed result")
	}
}

func checkTaskQuestionCancel(t *testing.T) {
	for _, fault := range []bool{false, true} {
		t.Run(fmt.Sprintf("settings_error=%t", fault), fixtureBubble(func(t *testing.T) { checkTaskQuestionCancelRow(t, fault) }))
	}
}

func checkTaskQuestionCancelRow(t *testing.T, fault bool) {
	f, chat, a, spec := newTaskPost(t)
	entered := make(chan struct{})
	settingsErr := errors.New("assistant settings unreadable after cancellation")
	f.e.deps.TaskChatDefaults = func(ctx context.Context) (string, string, error) {
		close(entered)
		<-ctx.Done()
		if fault {
			return "", "", errors.Join(ctx.Err(), settingsErr)
		}
		return "", "", ctx.Err()
	}
	request := advisorSource(t, f, a, "question", "cancel before posting")
	f.provider.set("T-1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return postTaskReply(request.ID), nil
	})
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	_, err := spec.RequestAdvice(ctx, request)
	designOK(t, err)
	awaitSignal(t, f.waitCtx, entered)
	cancel()
	_, err = spec.Join(f.ctx)
	if fault {
		if !errors.Is(err, settingsErr) {
			t.Fatal("cancellation hid settings failure", err)
		}
	} else {
		designOK(t, err)
	}
	questions, err := f.db.HumanQuestions(f.ctx, ref(a.task))
	designOK(t, err)
	_, turns, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	children := laneRows(t, f, a.runID)
	status := "interrupted"
	if fault {
		status = "failed"
	}
	if len(questions) != 0 || len(turns) != 0 || len(children) != 1 || children[0].Status != status {
		t.Fatal("cancellation posted a question or left the child open", questions, turns, children)
	}
	if fault && children[0].Failure != graph.InternalError {
		t.Fatal("settings failure recorded as cancellation", children)
	}
}

func checkPriorTaskQuestion(t *testing.T) { synctest.Test(t, bubblecheckPriorTaskQuestion) }

func bubblecheckPriorTaskQuestion(t *testing.T) {
	f, chat, a, _ := newTaskPost(t)
	request := advisorSource(t, f, a, "question", "old request")
	child, err := f.db.StartAdvisor(f.ctx, a.runID, request.ID, request.Kind, request.Body, f.clock.Now())
	designOK(t, err)
	value := agent.Advice{RequestID: request.ID, Verdict: "human", Summary: strings.Repeat("原文", 140) + "\nnext", Reason: "old reason", Instruction: "old instruction"}
	raw, err := json.Marshal(value)
	designOK(t, err)
	designOK(t, f.db.FinishAdvisor(f.ctx, child.ID, "succeeded", "", string(raw), f.clock.Now()))
	questions, err := f.db.HumanQuestions(f.ctx, ref(a.task))
	designOK(t, err)
	executionSQL(t, f, `UPDATE tasks SET status='paused',pause_reason='user_stop',execution_selected=0 WHERE goal_id='G-1' AND id='T-1'`)
	designOK(t, f.e.Reset(f.ctx))
	_, turns, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	if len(questions) != 1 || len(turns) != 1 || turns[0].TaskQuestionSeq != questions[0].Seq || turns[0].Answer != priorTaskQuestion(value) || !turns[0].CreatedAt.Equal(questions[0].At) {
		t.Fatal("old question changed identity, time or original text", questions, turns)
	}
}

func checkTaskQuestionResetChange(t *testing.T, change string) {
	f, chat, a, _ := newTaskPost(t)
	request := advisorSource(t, f, a, "question", "pending display")
	child, err := f.db.StartAdvisor(f.ctx, a.runID, request.ID, request.Kind, request.Body, f.clock.Now())
	designOK(t, err)
	body := fmt.Sprintf(`{"request_id":%d,"verdict":"human","summary":"pending","instruction":"choose","reason":"human"}`, request.ID)
	designOK(t, f.db.FinishAdvisor(f.ctx, child.ID, "succeeded", "", body, f.clock.Now()))
	designOK(t, f.db.FinishRun(f.ctx, a.runID, "interrupted", graph.Interrupted, "", f.clock.Now()))
	executionSQL(t, f, `UPDATE tasks SET status='paused',pause_reason='user_stop',execution_selected=0 WHERE goal_id='G-1' AND id='T-1'`)
	writer, err := store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer writer.Close()
	entered, release := make(chan struct{}), make(chan struct{})
	f.e.deps.TaskChatDefaults = func(ctx context.Context) (string, string, error) {
		close(entered)
		select {
		case <-release:
			return "", "sandbox", nil
		case <-ctx.Done():
			return "", "", ctx.Err()
		}
	}
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- f.e.Reset(ctx) }()
	awaitSignal(t, f.waitCtx, entered)
	switch change {
	case "answer":
		err = writer.Tell(f.ctx, ref(a.task), "human answer during reset", "human")
	case "close":
		_, err = writer.CloseGoal(f.ctx, "G-1", "no longer needed", "human")
	}
	close(release)
	resetErr := awaitSignal(t, f.waitCtx, done)
	designOK(t, err)
	designOK(t, resetErr)
	_, turns, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	if !f.e.reset || len(turns) != 0 || f.provider.count("T-1/reviewer") != 0 {
		t.Fatal("reset failed or republished a resolved question", f.e.reset, turns)
	}
	if change == "answer" {
		questions, err := f.db.HumanQuestions(f.ctx, ref(a.task))
		designOK(t, err)
		if len(questions) != 0 || f.task("T-1").PauseReason != "user_stop" {
			t.Fatal("reset lost the answer or changed the stop policy", questions, f.task("T-1"))
		}
	}
}

func checkTaskQuestionLanguage(t *testing.T, home string, overflow bool) {
	designOK(t, lang.Save(home, "ko"))
	t.Cleanup(func() { designOK(t, lang.Save(home, "ko")) })
	f, chat, a, spec := newTaskPost(t)
	request := advisorSource(t, f, a, "question", "language choice")
	entered, release := make(chan struct{}), make(chan struct{})
	f.provider.set("T-1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
		} else if !strings.Contains(briefJSON(req.Items), "at most 120") {
			return codex.Response{}, errors.New("translated overflow did not return a tool error")
		}
		recommendation := "short"
		if overflow && n == 0 {
			recommendation = strings.Repeat("界", 110)
		}
		return response(toolCall("submit_advice", map[string]any{
			"request_id": request.ID, "verdict": "human", "category": "outcome",
			"need": "need", "reason": "reason", "recommendation": recommendation,
		})), nil
	})
	f.e.deps.TaskChatDefaults = func(context.Context) (string, string, error) {
		return "", "sandbox", lang.Save(home, "ja")
	}
	_, err := spec.RequestAdvice(f.ctx, request)
	designOK(t, err)
	awaitSignal(t, f.waitCtx, entered)
	designOK(t, lang.Save(home, "en"))
	close(release)
	_, err = spec.Join(f.ctx)
	designOK(t, err)
	_, turns, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	want := fmt.Sprintf("T-%d · Need: need\nReason: reason\nRecommendation: short", a.task.Seq)
	if len(turns) != 1 || turns[0].Answer != want {
		t.Fatal("posting did not use the validated submission-time language", turns, want)
	}
	calls := 1
	if overflow {
		calls = 2
	}
	if f.provider.count("T-1/reviewer") != calls {
		t.Fatal("translated overflow did not continue the same child")
	}
	designOK(t, lang.Save(home, "ko"))
	f.e.deps.TaskChatDefaults = func(context.Context) (string, string, error) { return "", "sandbox", nil }
	executionSQL(t, f, `UPDATE tasks SET status='paused',pause_reason='user_stop',execution_selected=0 WHERE goal_id='G-1' AND id='T-1'`)
	designOK(t, f.e.Reset(f.ctx))
	_, after, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	if len(after) != 1 || after[0].TaskQuestionSeq != turns[0].TaskQuestionSeq || after[0].Answer != want {
		t.Fatal("reset translated an already stored question", after)
	}
}
