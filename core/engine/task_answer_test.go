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

func answerTaskInChat(t *testing.T, f *fixture, task, text string) int64 {
	questions, err := f.db.HumanQuestions(f.ctx, graph.TaskRef{GoalID: "g1", ID: task})
	designOK(t, err)
	if len(questions) != 1 {
		t.Fatal("expected one current human question", questions)
	}
	f.write(".theora/config/theora.json", `{}`)
	question := questions[0].Seq
	display := questions[0].Display
	if display == "" {
		display = priorTaskQuestion(agent.Advice{Summary: questions[0].Summary, Reason: questions[0].Reason, Instruction: questions[0].Instruction})
	}
	chat, _, err := f.db.PutTaskQuestion(f.ctx, graph.TaskRef{GoalID: "g1", ID: task}, question, taskContextModel, "sandbox", display, f.clock.Now())
	designOK(t, err)
	f.write(".theora/roles/designer/agent.md", strings.Repeat("Discuss designs and save drafts before replying. ", 100))
	turn := queueDesign(t, f, chat, text)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			found := false
			for _, tool := range req.Tools {
				found = found || tool.Name == "answer_task"
			}
			if !found {
				return codex.Response{}, fmt.Errorf("Task room did not expose answer_task")
			}
			return response(toolCall("answer_task", map[string]any{"question": question, "text": text})), nil
		}
		for _, item := range req.Items {
			if item.CallID == "answer_task" && strings.HasPrefix(item.Output, "tool_error:") {
				return codex.Response{}, fmt.Errorf("answer rejected: %s", item.Output)
			}
		}
		return designAnswer(req, "접수했습니다. 실제 반영은 구현자가 확인합니다."), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	if row.Error != "" || row.Answer == "" {
		t.Fatal("answering chat did not finish", row, f.log.String(), designRunEvents(t, f, row))
	}
	inputs, err := f.db.TaskInputHistory(f.ctx, graph.TaskRef{GoalID: "g1", ID: task})
	designOK(t, err)
	for _, input := range inputs {
		if input.Kind == "human_answer" && input.Body == text {
			questions, err := f.db.HumanQuestions(f.ctx, graph.TaskRef{GoalID: "g1", ID: task})
			designOK(t, err)
			if len(questions) != 0 {
				t.Fatal("accepted chat answer did not resolve the question", questions)
			}
			return input.ID
		}
	}
	t.Fatal("chat answer did not enter the canonical queue", inputs)
	return 0
}

func checkChatAnswerScope(t *testing.T) {
	for _, kind := range []string{"general", "forward"} {
		t.Run(kind, func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			f.write(".theora/config/theora.json", `{}`)
			f.write(".theora/roles/designer/agent.md", strings.Repeat("Discuss designs and save drafts before replying. ", 100))
			input := store.DesignTurnInput{Text: "external text is not a human answer", Model: taskContextModel, ScopeMode: "sandbox"}
			var chat int64
			var err error
			if kind == "forward" {
				chat, _, err = f.db.AddForwardChat(f.ctx, "forward:source:1:2:target", input, f.clock.Now(), true)
			} else {
				chat, _, err = f.db.AddDesignTurn(f.ctx, 0, input, f.clock.Now())
			}
			designOK(t, err)
			f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				for _, tool := range req.Tools {
					if tool.Name == "answer_task" {
						return codex.Response{}, fmt.Errorf("%s chat exposed answer_task", kind)
					}
				}
				return designAnswer(req, "ordinary reply"), nil
			})
			designOK(t, f.e.startDesigner(f.ctx))
			finishDesigner(t, f)
			_, turns, err := f.db.DesignChat(f.ctx, chat)
			designOK(t, err)
			if len(turns) != 1 || turns[0].Answer != "ordinary reply" || turns[0].Error != "" {
				t.Fatal("non-Task chat failed", turns, f.log.String())
			}
		})
	}
}

func seedChatAnswer(t *testing.T, f *fixture, run int64, text string) int64 {
	designOK(t, seedHumanQuestion(f, fmt.Sprint(run)))
	return answerTaskInChat(t, f, "t1", text)
}

func assertStoppedTaskInput(t *testing.T, f *fixture, run int64, text string, requests int) {
	pending, err := f.db.PendingTaskInputs(f.ctx, run)
	designOK(t, err)
	if len(pending) != 1 || pending[0].Body != text {
		t.Fatal("stop consumed the pending input", pending)
	}
	events, err := f.db.Events(f.ctx, run)
	designOK(t, err)
	count := 0
	for _, event := range events {
		if event.Kind == agent.ModelRequest {
			count++
		}
	}
	if count != requests {
		t.Fatal("stop left a new model request", count, requests)
	}
}

func checkChatAnswerRequestStop(t *testing.T, input bool) {
	f := newFixture(t, oneTask(), nil)
	designOK(t, f.db.ActivateTaskInputs(f.ctx))
	_, a := seedTaskImplementRun(t, f, "t1")
	if input {
		seedChatAnswer(t, f, a.runID, "keep after stop")
	}
	spec := taskInputSpec(f, a)
	record := spec.TaskRequest
	control, err := f.db.ExecutionControl(f.ctx)
	designOK(t, err)
	spec.TaskRequest = func(ctx context.Context, payload json.RawMessage, ids []int64) error {
		_, err := f.db.SelectExecution(ctx, store.ExecutionRequest{Scope: "task", Action: "stop", Target: "g1/t1", ExpectedGeneration: control.Generation})
		if err != nil {
			return err
		}
		return record(ctx, payload, ids)
	}
	_, err = agent.Run(f.ctx, spec)
	var stopped *agent.RunError
	if !errors.As(err, &stopped) || stopped.Failure != "interrupted" || !errors.Is(err, store.ErrTaskInputStopped) {
		t.Fatal("durable stop did not interrupt the request", err)
	}
	if f.provider.count("t1/implementer") != 0 {
		t.Fatal("deselected request reached the provider")
	}
	if input {
		assertStoppedTaskInput(t, f, a.runID, "keep after stop", 0)
	}
}

func checkChatAnswerDelivery(t *testing.T) {
	t.Run("tool scope", checkChatAnswerScope)
	for _, input := range []bool{false, true} {
		t.Run(fmt.Sprintf("stop at request/%t", input), func(t *testing.T) { checkChatAnswerRequestStop(t, input) })
	}
	for _, phase := range []string{"running", "gate", "restart"} {
		t.Run(phase, func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			designOK(t, f.db.ActivateTaskInputs(f.ctx))
			_, a := seedTaskImplementRun(t, f, "t1")
			if phase == "gate" {
				id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "gate", Attempt: 1, Round: 1, StartedAt: f.clock.Now()})
				designOK(t, err)
				seedChatAnswer(t, f, a.runID, "keep me")
				pending, err := f.db.PendingTaskInputs(f.ctx, a.runID)
				designOK(t, err)
				if len(pending) != 1 {
					t.Fatal("gate consumed chat answer", pending)
				}
				designOK(t, f.db.FinishRun(f.ctx, id, "succeeded", "", "{}", store.Usage{}, f.clock.Now()))
			} else {
				seedChatAnswer(t, f, a.runID, "keep me")
			}
			ctx, cancel := context.WithCancel(f.waitCtx)
			defer cancel()
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				assertTaskInputBodies(t, req, "keep me")
				requireText(t, requestText(req), "human_answer")
				if phase == "restart" {
					cancel()
					return codex.Response{}, ctx.Err()
				}
				return response(toolCall("submit", map[string]any{"summary": "answered", "tests_run": []string{}})), nil
			})
			_, err := agent.Run(ctx, taskInputSpec(f, a))
			if phase == "restart" {
				if err == nil {
					t.Fatal("request was not interrupted")
				}
				continueTaskInput(t, f, a)
			} else {
				designOK(t, err)
			}
			inputs, err := f.db.TaskInputHistory(f.ctx, ref(a.task))
			designOK(t, err)
			if len(inputs) != 1 {
				t.Fatal("chat answer was duplicated", inputs)
			}
			pending, err := f.db.PendingTaskInputs(f.ctx, a.runID)
			designOK(t, err)
			if len(pending) != 0 {
				t.Fatal("chat answer was not marked delivered", pending)
			}
		})
	}
}
