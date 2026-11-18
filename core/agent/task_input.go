package agent

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/codex"
)

type TaskInput struct {
	ID         int64
	Kind, Body string
}

func (l *loop) mainRequest(ctx context.Context) (codex.Request, error) {
	inputs, err := l.taskInputs(ctx)
	if err != nil {
		return codex.Request{}, err
	}
	req := l.frame
	req.CLI = l.cliContext()
	req.Items = append([]codex.Item(nil), l.result.Conversation.Items...)
	for _, input := range inputs {
		req.Items = append(req.Items, codex.Item{Kind: "message", Role: "user", Text: fmt.Sprintf("# Task input %d (%s)\n\n%s", input.ID, input.Kind, input.Body)})
	}
	req.NeedsWindow = l.requestWindow(req)
	l.lastRequest = req
	l.lastRequest.Items = append([]codex.Item(nil), req.Items...)
	data, err := l.requestPayload(req)
	if err != nil {
		return codex.Request{}, err
	}
	if err := l.taskRequest(ctx, data, inputs); err != nil {
		return codex.Request{}, err
	}
	l.result.Conversation.Items = req.Items
	return req, ctx.Err()
}

func (l *loop) taskInputs(ctx context.Context) ([]TaskInput, error) {
	if l.spec.Role != "implementer" || l.spec.Lane || l.spec.TaskInputs == nil || l.spec.Sink == nil {
		return nil, nil
	}
	inputs, err := l.spec.TaskInputs(ctx)
	if err != nil {
		return nil, fmt.Errorf("read task inputs: %w", err)
	}
	return inputs, nil
}

func (l *loop) taskRequest(ctx context.Context, data json.RawMessage, inputs []TaskInput) error {
	if len(inputs) == 0 && (l.spec.TaskRequest == nil || l.spec.Role != "implementer" || l.spec.Lane || l.spec.Sink == nil) {
		return l.emit(ModelRequest, data)
	}
	if l.spec.TaskRequest == nil {
		return &RunError{Failure: "internal_error", Cause: fmt.Errorf("task inputs require an atomic request writer")}
	}
	ids := make([]int64, len(inputs))
	for i, input := range inputs {
		ids[i] = input.ID
	}
	err := l.spec.TaskRequest(ctx, data, ids)
	if err == nil {
		err = l.requests.record(ModelRequest, data)
	}
	if err != nil {
		return fmt.Errorf("record task request: %w", err)
	}
	return nil
}

func (l *loop) taskSubmit(ctx context.Context) (string, error) {
	inputs, err := l.taskInputs(ctx)
	if err != nil || len(inputs) == 0 {
		return "", err
	}
	l.pauseCalls = true
	return "미전달 Task 입력이 있다. 다음 요청의 지시를 읽고 계속하라.", nil
}
