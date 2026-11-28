package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkGoalRoomQuestionFlow(t *testing.T) {
	f := newDesignFixture(t, []graph.Task{{ID: "T-1", Touches: []string{"t1.txt"}}, {ID: "T-2", Touches: []string{"t2.txt"}}})
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Judge only the supplied question. ", 150))
	f.write(".theora/roles/advisor/tools.md", "Read only; end with submit_advice.")
	f.deps.TaskChatDefaults = func(context.Context) (string, string, error) { return taskContextModel, "sandbox", nil }
	f.e = New(f.deps)

	tasks := []string{"T-1", "T-2"}
	var answers []store.TaskAnswer
	var notices []string
	for _, task := range tasks {
		seq, notice := postGoalRoomQuestion(t, f, task)
		answers = append(answers, store.TaskAnswer{Question: seq, Text: "Confirmed result for " + task})
		notices = append(notices, notice)
	}
	rooms, err := f.db.DesignChats(f.ctx)
	designOK(t, err)
	if len(rooms) != 1 || rooms[0].GoalID != f.goalID {
		t.Fatal("both Tasks should post to one Goal room", rooms)
	}
	chat := rooms[0].ID
	_, before, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	if len(before) != len(tasks) {
		t.Fatal("each Task needs one visible question", before)
	}
	for i, answer := range answers {
		requireText(t, notices[i], fmt.Sprintf("사람 질문 seq %d · Goal 대화 %d에 게시했다", answer.Question, chat))
		if before[i].Kind != "task_question" || before[i].TaskQuestionSeq != answer.Question {
			t.Fatal("question turn is not linked to its source", before[i], answer)
		}
	}

	f.e = New(f.deps)
	designOK(t, f.e.Reset(f.ctx))
	_, after, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	if len(after) != len(before) || after[0].ID != before[0].ID || after[1].ID != before[1].ID {
		t.Fatal("engine restart changed or duplicated question turns", before, after)
	}

	answerGoalRoomQuestions(t, f, chat, tasks, answers)
	for i, task := range tasks {
		answer := answers[i]
		f.provider.set(task+"/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			assertTaskInputBodies(t, req, answer.Text)
			requireText(t, requestText(req), fmt.Sprintf("Human question %d (run ", answer.Question))
			return writeSubmit(task+".txt", "answered\n"), nil
		})
	}
	f.done()
}

func postGoalRoomQuestion(t *testing.T, f *fixture, task string) (int64, string) {
	t.Helper()
	_, a := seedTaskImplementRun(t, f, task)
	f.provider.set(task+"/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return postTaskReply(flowRequestID(req)), nil
	})
	var notice string
	stop := errors.New("engine restart after question delivery")
	f.provider.set(task+"/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return response(toolCall("ask_reviewer", map[string]string{"question": "Which result should " + task + " implement?"})), nil
		case 1:
			return response(toolCall("wait_answer", struct{}{})), nil
		default:
			for _, item := range req.Items {
				if item.Kind == "function_call_output" && item.CallID == "wait_answer" {
					notice = item.Output
				}
			}
			return codex.Response{}, stop
		}
	})
	// Leave the root run open, as it would be on process death.
	if _, err := f.e.runAdvised(f.ctx, a, taskInputSpec(f, a)); !errors.Is(err, stop) {
		t.Fatal("implementation did not reach the posting result", task, err, f.log.String())
	}
	questions, err := f.db.HumanQuestions(f.ctx, ref(a.task))
	designOK(t, err)
	if len(questions) != 1 {
		t.Fatal("expected one human question", task, questions, laneRows(t, f, a.runID), f.log.String())
	}
	f.provider.set(task+"/reviewer", nil)
	return questions[0].Seq, notice
}

func answerGoalRoomQuestions(t *testing.T, f *fixture, chat int64, tasks []string, answers []store.TaskAnswer) {
	t.Helper()
	turn := queueDesign(t, f, chat, answers[0].Text+"\n"+answers[1].Text)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n != 0 || !taskAnswerReplySchema(req) {
			return codex.Response{}, fmt.Errorf("Goal room did not accept task_answers: %s", requestText(req))
		}
		for i, task := range tasks {
			requireText(t, requestText(req), fmt.Sprintf("다른 agent 자료 · Task %s/%s · 질문 seq %d", f.goalID, task, answers[i].Question))
		}
		return response(toolCall("reply", map[string]any{"text": "두 Task에 답을 접수했습니다.", "task_answers": answers})), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, turn); row.Answer != "두 Task에 답을 접수했습니다." || row.Error != "" {
		t.Fatal("designer did not finish the reply", row, f.log.String())
	}
}
