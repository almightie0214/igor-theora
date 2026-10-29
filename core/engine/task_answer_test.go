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
	"github.com/almightie0214/igor-theora/core/store"
)

func answerTaskInChat(t *testing.T, f *fixture, task, text string, target ...int64) int64 {
	selected := currentTaskAnswerQuestion(t, f, task, target)
	f.write(".theora/config/theora.json", `{}`)
	question := selected.Seq
	display := selected.Display
	if display == "" {
		display = priorTaskQuestion(agent.Advice{Summary: selected.Summary, Reason: selected.Reason, Instruction: selected.Instruction})
	}
	chat, _, err := f.db.PutTaskQuestion(f.ctx, graph.TaskRef{GoalID: "g1", ID: task}, question, taskContextModel, "sandbox", display, f.clock.Now())
	designOK(t, err)
	f.write(".theora/roles/designer/agent.md", strings.Repeat("Discuss designs and save drafts before replying. ", 100))
	turn := queueDesign(t, f, chat, text)
	firstRequest := f.provider.count("/designer")
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == firstRequest {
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
		if input.Kind == "human_answer" && strings.HasPrefix(input.Body, fmt.Sprintf("Human question %d (run ", question)) && strings.HasSuffix(input.Body, "Human answer:\n"+text) {
			questions, err := f.db.HumanQuestions(f.ctx, graph.TaskRef{GoalID: "g1", ID: task})
			designOK(t, err)
			for _, current := range questions {
				if current.Seq == question {
					t.Fatal("accepted chat answer did not resolve the question", questions)
				}
			}
			return input.ID
		}
	}
	t.Fatalf("chat answer %q did not enter the canonical queue: %+v", text, inputs)
	return 0
}

func currentTaskAnswerQuestion(t *testing.T, f *fixture, task string, target []int64) store.HumanQuestion {
	questions, err := f.db.HumanQuestions(f.ctx, graph.TaskRef{GoalID: "g1", ID: task})
	designOK(t, err)
	if len(target) == 0 && len(questions) == 1 {
		return questions[0]
	}
	for _, question := range questions {
		if len(target) > 0 && question.Seq == target[0] {
			return question
		}
	}
	t.Fatal("expected an explicit current human question", target, questions)
	return store.HumanQuestion{}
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
	if len(pending) != 1 || (pending[0].Body != text && !(pending[0].Kind == "human_answer" && strings.HasSuffix(pending[0].Body, "Human answer:\n"+text))) {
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
	t.Run("explicit question sources across restart", checkChatAnswerSources)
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

func checkChatAnswerSources(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	designOK(t, f.db.ActivateTaskInputs(f.ctx))
	_, a := seedTaskImplementRun(t, f, "t1")
	first := chatAnswerQuestion(t, f, a.runID, "Select an account")
	second := chatAnswerQuestion(t, f, a.runID, "Choose the result")
	secondID := answerTaskInChat(t, f, "t1", "승인합니다", second.Seq)
	firstID := answerTaskInChat(t, f, "t1", "승인합니다", first.Seq)
	sources := chatAnswerEvents(t, f)
	questions := []store.HumanQuestion{second, first}
	ids := []int64{secondID, firstID}
	answers := []string{"승인합니다", "승인합니다"}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if err := checkAnswerRequestSources(req, questions, ids, answers, sources); err != nil {
			t.Error(err)
			return codex.Response{}, err
		}
		return response(toolCall("submit", map[string]any{"summary": "accepted", "tests_run": []string{}})), nil
	})
	designOK(t, f.db.Close())
	var err error
	f.db, err = store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	f.e.deps.Store = f.db
	// Restart before the first request must retain question/answer attribution.
	_, err = agent.Run(f.ctx, taskInputSpec(f, a))
	designOK(t, err)
	history, err := f.e.advisorHistory(f.ctx, a)
	designOK(t, err)
	for n, q := range questions {
		start := strings.Index(history, fmt.Sprintf("Task input %d (human_answer):", ids[n]))
		if start < 0 {
			t.Fatal("advisor history lost accepted answer", ids[n], history)
		}
		block, _, _ := strings.Cut(history[start:], "\n\nTask input ")
		for _, want := range []string{fmt.Sprintf("Human question %d (run %d):", q.Seq, q.RunID), q.Summary, q.Reason, q.Instruction, sources[q.Seq].Payload, answers[n]} {
			if !strings.Contains(block, want) {
				t.Errorf("advisor input %d lost %q: %s", ids[n], want, block)
			}
		}
	}
	pending, err := f.db.PendingTaskInputs(f.ctx, a.runID)
	designOK(t, err)
	if len(pending) != 0 {
		t.Fatal("delivered answers remained pending", pending)
	}
}

func chatAnswerQuestion(t *testing.T, f *fixture, parent int64, need string) store.HumanQuestion {
	body, err := json.Marshal(map[string]string{"advisor_question": need})
	designOK(t, err)
	designOK(t, f.db.AppendEvent(f.ctx, parent, "note", string(body), f.clock.Now()))
	events, err := f.db.Events(f.ctx, parent)
	designOK(t, err)
	source := events[len(events)-1].Seq
	child, err := f.db.StartAdvisor(f.ctx, parent, source, "question", string(body), f.clock.Now())
	designOK(t, err)
	result, err := json.Marshal(map[string]any{"request_id": source, "verdict": "human", "summary": need, "instruction": "Tell: " + need, "reason": "Human decides: " + need})
	designOK(t, err)
	designOK(t, f.db.FinishAdvisor(f.ctx, child.ID, "succeeded", "", string(result), store.Usage{}, f.clock.Now()))
	questions, err := f.db.HumanQuestions(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
	designOK(t, err)
	return questions[len(questions)-1]
}

func chatAnswerEvents(t *testing.T, f *fixture) map[int64]store.Event {
	runs, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: store.DesignGoal, ID: store.DesignTask}, nil)
	designOK(t, err)
	out := make(map[int64]store.Event)
	for _, run := range runs {
		events, err := f.db.Events(f.ctx, run.ID)
		designOK(t, err)
		for _, event := range events {
			var note struct {
				Answer struct {
					Question int64 `json:"question"`
				} `json:"task_chat_answer"`
			}
			if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Answer.Question > 0 {
				out[note.Answer.Question] = event
			}
		}
	}
	return out
}

func checkAnswerRequestSources(req codex.Request, questions []store.HumanQuestion, ids []int64, answers []string, sources map[int64]store.Event) error {
	var inputs []string
	for _, item := range req.Items {
		if strings.HasPrefix(item.Text, "# Task input ") {
			inputs = append(inputs, item.Text)
		}
	}
	if len(inputs) != len(questions) {
		return fmt.Errorf("provider got %d inputs, want %d", len(inputs), len(questions))
	}
	for n, q := range questions {
		source := sources[q.Seq]
		if source.Seq == 0 {
			return fmt.Errorf("missing canonical answer source for question %d", q.Seq)
		}
		for _, want := range []string{fmt.Sprintf("# Task input %d (human_answer)", ids[n]), fmt.Sprintf("Human question %d (run %d):", q.Seq, q.RunID), q.Summary, q.Reason, q.Instruction, fmt.Sprintf("Answer source event %d (run %d):", source.Seq, source.RunID), source.Payload, "Human answer:\n" + answers[n]} {
			if !strings.Contains(inputs[n], want) {
				return fmt.Errorf("provider input %d lost %q: %s", ids[n], want, inputs[n])
			}
		}
		if strings.Contains(inputs[n], fmt.Sprintf("Human question %d (run ", questions[1-n].Seq)) {
			return fmt.Errorf("provider input %d attributed to another question: %s", ids[n], inputs[n])
		}
	}
	return nil
}
