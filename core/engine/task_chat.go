package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type taskAdvice struct {
	agent.Advice
	Display string `json:"display,omitempty"`
}

func taskAdviceData(request agent.AdviceRequest, value agent.Advice) ([]byte, error) {
	body, err := agent.TaskQuestionBody(request.Language, request.TaskNumber, value)
	if err != nil {
		return nil, err
	}
	return json.Marshal(taskAdvice{Advice: value, Display: body})
}

func (e *Engine) taskChatDefaults(ctx context.Context) (string, string, error) {
	if e.deps.TaskChatDefaults == nil {
		return "", "sandbox", nil
	}
	return e.deps.TaskChatDefaults(ctx)
}

func (e *Engine) storeTaskAdvice(ctx context.Context, id int64, status string, fail graph.Failure, result string, usage store.Usage, at time.Time) (int64, int64, error) {
	var value taskAdvice
	if err := json.Unmarshal([]byte(result), &value); err != nil {
		return 0, 0, err
	}
	if status != "succeeded" || value.Verdict != "human" {
		return 0, 0, e.deps.Store.FinishAdvisor(ctx, id, status, fail, result, usage, at)
	}
	model, mode, err := e.taskChatDefaults(ctx)
	if err != nil {
		// Keep the canonical result pending display when settings cannot be read.
		return 0, 0, errors.Join(err, e.deps.Store.FinishAdvisor(ctx, id, status, fail, result, usage, at))
	}
	if value.Display == "" {
		value.Display = priorTaskQuestion(value.Advice)
	}
	return e.deps.Store.FinishTaskAdvisor(ctx, id, status, fail, result, usage, at, model, mode, value.Display)
}

func priorTaskQuestion(value agent.Advice) string {
	return value.Summary + "\n" + value.Reason + "\n" + value.Instruction
}

func (e *Engine) resetTaskQuestions(ctx context.Context) error {
	tasks, _, err := e.graph(ctx)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if task.Status == graph.Done || task.Status == graph.Blocked && strings.HasPrefix(task.BlockedReason, "closed: ") {
			continue
		}
		questions, err := e.deps.Store.HumanQuestions(ctx, ref(task))
		if err != nil {
			return err
		}
		for _, question := range questions {
			if err := e.displayTaskQuestion(ctx, task, question); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *Engine) displayTaskQuestion(ctx context.Context, task graph.Task, question store.HumanQuestion) error {
	body := question.Display
	if body == "" {
		body = priorTaskQuestion(agent.Advice{Summary: question.Summary, Reason: question.Reason, Instruction: question.Instruction})
	}
	model, mode, err := e.taskChatDefaults(ctx)
	if err != nil {
		return err
	}
	_, _, err = e.deps.Store.PutTaskQuestion(ctx, ref(task), question.Seq, model, mode, body, question.At)
	if err != nil {
		return fmt.Errorf("display task question %d: %w", question.Seq, err)
	}
	return nil
}
