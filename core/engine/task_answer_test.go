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
	"testing/synctest"
)

const chatInterpretationHeader = "Designer interpretation (not a human decision; anything absent from the human's words is undecided):\n"

func answerTaskInChat(t *testing.T, f *fixture, task, text string, target ...int64) int64 {
	selected := currentTaskAnswerQuestion(t, f, task, target)
	f.write(".theora/config/theora.json", `{}`)
	question := selected.Seq
	display := selected.Display
	if display == "" {
		display = priorTaskQuestion(agent.Advice{Summary: selected.Summary, Reason: selected.Reason, Instruction: selected.Instruction})
	}
	chat, _, err := f.db.CompleteTaskQuestion(f.ctx, graph.TaskRef{GoalID: "G-1", ID: task}, question, taskContextModel, "sandbox", display, f.clock.Now())
	designOK(t, err)
	f.write(".theora/roles/designer/agent.md", strings.Repeat("Discuss designs and save drafts before replying. ", 100))
	turn := queueDesign(t, f, chat, text)
	firstRequest := f.provider.count("/designer")
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == firstRequest {
			if !taskAnswerReplySchema(req) {
				return codex.Response{}, fmt.Errorf("Goal room did not expose reply.task_answers")
			}
			return response(toolCall("reply", map[string]any{"text": "Task가 이 답으로 다시 진행합니다.", "task_answers": []map[string]any{{"question": question, "text": text}}})), nil
		}
		return codex.Response{}, fmt.Errorf("answer reply rejected: %s", requestText(req))
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	if row.Error != "" || row.Answer == "" {
		t.Fatal("answering chat did not finish", row, f.log.String(), designRunEvents(t, f, row))
	}
	inputs, err := f.db.TaskInputHistory(f.ctx, graph.TaskRef{GoalID: "G-1", ID: task})
	designOK(t, err)
	for _, input := range inputs {
		if input.Kind == "human_answer" && strings.HasPrefix(input.Body, fmt.Sprintf("Human question %d (run ", question)) && strings.HasSuffix(input.Body, chatInterpretationHeader+text) {
			questions, err := f.db.HumanQuestions(f.ctx, graph.TaskRef{GoalID: "G-1", ID: task})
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

func taskAnswerReplySchema(req codex.Request) bool {
	for _, tool := range req.Tools {
		if tool.Name == "reply" {
			var schema struct {
				Properties map[string]json.RawMessage `json:"properties"`
			}
			if json.Unmarshal(tool.Parameters, &schema) == nil {
				return schema.Properties["task_answers"] != nil
			}
		}
	}
	return false
}

func checkHumanCardConclusion(t *testing.T, rejected bool) {
	f, entered := humanWaitFixture(t)
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	question := currentTaskAnswerQuestion(t, f, "T-1", nil)
	f.write(".theora/config/theora.json", `{}`)
	f.write(".theora/roles/designer/agent.md", strings.Repeat("Discuss designs and save drafts before replying. ", 100))
	chat, _, err := f.db.CompleteTaskQuestion(f.ctx, ref(f.task("T-1")), question.Seq, taskContextModel, "sandbox", "human decides", f.clock.Now())
	designOK(t, err)
	input, err := f.db.AcceptDesignTurn(f.ctx, chat, store.DesignTurnInput{Text: "그렇게 해", Model: taskContextModel, AcceptsChoices: true}, f.clock.Now())
	designOK(t, err)
	card := json.RawMessage(`{"questions":[{"title":"이 방향인가요?","options":[{"id":"a","label":"진행"},{"id":"b","label":"다시 논의"}],"recommended":"a"}]}`)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		args := map[string]any{"text": "진행 방향을 선택해 주세요", "decision": card}
		if rejected && n == 0 {
			args["task_answers"] = []map[string]any{{"question": question.Seq, "text": "사람의 답"}}
		} else if rejected {
			found := false
			for _, item := range req.Items {
				found = found || item.CallID == "reply" && strings.HasPrefix(item.Output, "tool_error:")
			}
			if !found {
				return codex.Response{}, fmt.Errorf("combined reply did not return tool_error")
			}
		}
		return response(toolCall("reply", args)), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	row := readDesignTurn(t, f, input.DesignTurn)
	if row.Error != "" || row.Answer == "" || len(row.Decision) == 0 {
		t.Fatal("expected completed reply with decision card", row)
	}
	inputs, err := f.db.TaskInputHistory(f.ctx, ref(f.task("T-1")))
	designOK(t, err)
	synctest.Wait()
	wait, err := f.db.TaskAnswerWait(f.ctx, ref(f.task("T-1")))
	designOK(t, err)
	if len(inputs) != 0 || wait.ID != question.Seq || f.provider.count("T-1/implementer") != 1 {
		t.Fatal("decision card moved the waiting Task", inputs, wait, f.runs("T-1"))
	}
	answer, err := f.db.AnswerDesignChoice(f.ctx, chat, row.ID, []store.DesignAnswer{{OptionID: "a"}}, store.DesignTurnInput{RequestID: "human-conclusion"}, f.clock.Now())
	designOK(t, err)
	f.provider.set("/designer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "Task가 이 답으로 다시 진행합니다.", "task_answers": []map[string]any{{"question": question.Seq, "text": "사람의 답"}}})), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, answer.DesignTurn); row.Answer == "" || row.Error != "" {
		t.Fatal("conclusion reply did not finish", row)
	}
	inputs, err = f.db.TaskInputHistory(f.ctx, ref(f.task("T-1")))
	designOK(t, err)
	if len(inputs) != 1 || inputs[0].Kind != "human_answer" {
		t.Fatal("conclusion did not accept exactly one answer", inputs)
	}
	f.done()
	if f.provider.count("T-1/implementer") != 2 || len(runsAt(f.runs("T-1"), "implement")) != 1 {
		t.Fatal("conclusion did not resume the waiting implementation", f.runs("T-1"))
	}
}

func checkHumanReplyFailure(t *testing.T) {
	f, entered := humanWaitFixture(t)
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	question := currentTaskAnswerQuestion(t, f, "T-1", nil)
	f.write(".theora/config/theora.json", `{}`)
	f.write(".theora/roles/designer/agent.md", strings.Repeat("Discuss designs and save drafts before replying. ", 100))
	chat, _, err := f.db.CompleteTaskQuestion(f.ctx, ref(f.task("T-1")), question.Seq, taskContextModel, "sandbox", "human decides", f.clock.Now())
	designOK(t, err)
	turn := queueDesign(t, f, chat, "사람의 답")
	executionSQL(t, f, fmt.Sprintf(`CREATE TRIGGER fail_answer_reply BEFORE UPDATE OF answer ON design_turns WHEN NEW.id=%d AND NEW.answer IS NOT NULL BEGIN SELECT RAISE(FAIL,'reply write failed'); END`, turn.ID))
	f.provider.set("/designer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "Task가 이 답으로 다시 진행합니다.", "task_answers": []map[string]any{{"question": question.Seq, "text": "사람의 답"}}})), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	slot := f.e.designers[chat]
	err = waitDesigner(t, f, slot)
	if err == nil || !strings.Contains(err.Error(), "reply write failed") {
		t.Fatal("completion write failure not propagated", err)
	}
	delete(f.e.designers, chat)
	row := readDesignTurn(t, f, turn)
	assertDesignInternalFailure(t, f, row)
	inputs, err := f.db.TaskInputHistory(f.ctx, ref(f.task("T-1")))
	designOK(t, err)
	synctest.Wait()
	wait, err := f.db.TaskAnswerWait(f.ctx, ref(f.task("T-1")))
	designOK(t, err)
	if len(inputs) != 0 || wait.ID != question.Seq || f.provider.count("T-1/implementer") != 1 {
		t.Fatal("failed reply accepted an answer or moved Task", inputs, wait)
	}
}

func currentTaskAnswerQuestion(t *testing.T, f *fixture, task string, target []int64) store.HumanQuestion {
	questions, err := f.db.HumanQuestions(f.ctx, graph.TaskRef{GoalID: "G-1", ID: task})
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
	for _, kind := range []string{"general", "forward", "questionless Goal"} {
		t.Run(kind, parallelFixtureBubble(func(t *testing.T) {
			f := newDesignFixture(t, oneTask())
			input := store.DesignTurnInput{Text: "ordinary design request", Model: taskContextModel, ScopeMode: "sandbox"}
			var chat int64
			var err error
			switch kind {
			case "forward":
				chat, _, err = f.db.AddForwardChat(f.ctx, "forward:source:1:2:target", input, f.clock.Now(), true)
			case "questionless Goal":
				input.GoalID = f.goalID
				var delivery store.DesignDelivery
				delivery, err = f.db.AcceptDesignTurn(f.ctx, 0, input, f.clock.Now())
				chat = delivery.ChatID
			default:
				chat, _, err = f.db.AddDesignTurn(f.ctx, 0, input, f.clock.Now())
			}
			designOK(t, err)
			f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				if taskAnswerReplySchema(req) {
					return codex.Response{}, fmt.Errorf("%s chat exposed reply.task_answers", kind)
				}
				return designAnswer(req, "ordinary reply"), nil
			})
			designOK(t, f.e.startDesigner(f.ctx))
			finishDesigner(t, f)
			room, turns, err := f.db.DesignChat(f.ctx, chat)
			designOK(t, err)
			if room.GoalID != input.GoalID || len(turns) != 1 || turns[0].Answer != "ordinary reply" || turns[0].Error != "" {
				t.Fatal("chat without answer scope failed", room, turns, f.log.String())
			}
		}))
	}
}

func seedChatAnswer(t *testing.T, f *fixture, run int64, text string) int64 {
	designOK(t, seedHumanQuestion(f, fmt.Sprint(run)))
	return answerTaskInChat(t, f, "T-1", text)
}

func assertStoppedTaskInput(t *testing.T, f *fixture, run int64, text string, requests int) {
	pending, err := f.db.PendingTaskInputs(f.ctx, run)
	designOK(t, err)
	if len(pending) != 1 || (pending[0].Body != text && !(pending[0].Kind == "human_answer" && (strings.HasSuffix(pending[0].Body, "Human answer:\n"+text) || strings.HasSuffix(pending[0].Body, chatInterpretationHeader+text)))) {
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
	_, a := seedTaskImplementRun(t, f, "T-1")
	if input {
		seedChatAnswer(t, f, a.runID, "keep after stop")
	}
	spec := taskInputSpec(f, a)
	record := spec.TaskRequest
	control, err := f.db.ExecutionControl(f.ctx)
	designOK(t, err)
	spec.TaskRequest = func(ctx context.Context, payload json.RawMessage, ids []int64) error {
		_, err := f.db.SelectExecution(ctx, store.ExecutionRequest{Scope: "task", Action: "stop", Target: "G-1/T-1", ExpectedGeneration: control.Generation})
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
	if f.provider.count("T-1/implementer") != 0 {
		t.Fatal("deselected request reached the provider")
	}
	if input {
		assertStoppedTaskInput(t, f, a.runID, "keep after stop", 0)
	}
}

func checkChatAnswerDelivery(t *testing.T) {
	t.Run("explicit question sources across restart", checkChatAnswerSources)
	for _, input := range []bool{false, true} {
		t.Run(fmt.Sprintf("stop at request/%t", input), fixtureBubble(func(t *testing.T) { checkChatAnswerRequestStop(t, input) }))
	}
	for _, phase := range []string{"running", "gate", "restart"} {
		t.Run(phase, fixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			_, a := seedTaskImplementRun(t, f, "T-1")
			if phase == "gate" {
				id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Stage: "gate", Attempt: 1, Round: 1, StartedAt: f.clock.Now()})
				designOK(t, err)
				seedChatAnswer(t, f, a.runID, "keep me")
				pending, err := f.db.PendingTaskInputs(f.ctx, a.runID)
				designOK(t, err)
				if len(pending) != 1 {
					t.Fatal("gate consumed chat answer", pending)
				}
				designOK(t, f.db.FinishRun(f.ctx, id, "succeeded", "", "{}", f.clock.Now()))
			} else {
				seedChatAnswer(t, f, a.runID, "keep me")
			}
			ctx, cancel := context.WithCancel(f.waitCtx)
			defer cancel()
			f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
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
		}))
	}
}

func checkChatAnswerSources(t *testing.T) { synctest.Test(t, bubblecheckChatAnswerSources) }

func bubblecheckChatAnswerSources(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedTaskImplementRun(t, f, "T-1")
	first := chatAnswerQuestion(t, f, a.runID, "Select an account")
	second := chatAnswerQuestion(t, f, a.runID, "Choose the result")
	secondID := answerTaskInChat(t, f, "T-1", "승인합니다", second.Seq)
	firstID := answerTaskInChat(t, f, "T-1", "승인합니다", first.Seq)
	questions := []store.HumanQuestion{second, first}
	ids := []int64{secondID, firstID}
	sources := chatAnswerSources(t, f, ids)
	answers := []string{"승인합니다", "승인합니다"}
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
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
		src := sources[ids[n]]
		sourceLine := fmt.Sprintf(`Answer source: Goal chat %d, turns %d..%d (Task input %d). The human's words are not in this input; read them with read_goal_chat {"input": %d}. Only the human's words decide.`, src.Chat, src.From, src.To, ids[n], ids[n])
		for _, want := range []string{fmt.Sprintf("Human question %d (run %d):", q.Seq, q.RunID), q.Summary, q.Reason, q.Instruction, sourceLine, chatInterpretationHeader + answers[n]} {
			if !strings.Contains(block, want) {
				t.Errorf("advisor input %d lost %q: %s", ids[n], want, block)
			}
		}
		if strings.Contains(block, "Human answer:") {
			t.Errorf("advisor input %d retained Human answer label: %s", ids[n], block)
		}
	}
	pending, err := f.db.PendingTaskInputs(f.ctx, a.runID)
	designOK(t, err)
	if len(pending) != 0 {
		t.Fatal("delivered answers remained pending", pending)
	}
}

func chatAnswerQuestion(t *testing.T, f *fixture, parent int64, need string) store.HumanQuestion {
	event, err := f.db.RecordDecisionQuestion(f.ctx, parent, need, need, "", 0, f.clock.Now())
	designOK(t, err)
	source := event.Seq
	child, err := f.db.StartAdvisor(f.ctx, parent, source, "question", event.Payload, f.clock.Now())
	designOK(t, err)
	result, err := json.Marshal(map[string]any{"request_id": source, "verdict": "human", "summary": need, "instruction": "Tell: " + need, "reason": "Human decides: " + need})
	designOK(t, err)
	designOK(t, f.db.FinishAdvisor(f.ctx, child.ID, "succeeded", "", string(result), f.clock.Now()))
	questions, err := f.db.HumanQuestions(f.ctx, graph.TaskRef{GoalID: "G-1", ID: "T-1"})
	designOK(t, err)
	return questions[len(questions)-1]
}

func chatAnswerSources(t *testing.T, f *fixture, ids []int64) map[int64]store.AnswerSource {
	out := make(map[int64]store.AnswerSource, len(ids))
	for _, id := range ids {
		src, err := f.db.AnswerSource(f.ctx, "G-1", id)
		designOK(t, err)
		out[id] = src
	}
	return out
}

func checkAnswerRequestSources(req codex.Request, questions []store.HumanQuestion, ids []int64, answers []string, sources map[int64]store.AnswerSource) error {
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
		src := sources[ids[n]]
		if src.Chat == 0 || src.To == 0 {
			return fmt.Errorf("missing canonical answer source for input %d", ids[n])
		}
		sourceLine := fmt.Sprintf(`Answer source: Goal chat %d, turns %d..%d (Task input %d). The human's words are not in this input; read them with read_goal_chat {"input": %d}. Only the human's words decide.`, src.Chat, src.From, src.To, ids[n], ids[n])
		for _, want := range []string{fmt.Sprintf("# Task input %d (human_answer)", ids[n]), fmt.Sprintf("Human question %d (run %d):", q.Seq, q.RunID), q.Summary, q.Reason, q.Instruction, sourceLine, chatInterpretationHeader + answers[n]} {
			if !strings.Contains(inputs[n], want) {
				return fmt.Errorf("provider input %d lost %q: %s", ids[n], want, inputs[n])
			}
		}
		if strings.Contains(inputs[n], "Human answer:") {
			return fmt.Errorf("provider input %d retained Human answer label: %s", ids[n], inputs[n])
		}
		if strings.Contains(inputs[n], fmt.Sprintf("Human question %d (run ", questions[1-n].Seq)) {
			return fmt.Errorf("provider input %d attributed to another question: %s", ids[n], inputs[n])
		}
	}
	return nil
}
