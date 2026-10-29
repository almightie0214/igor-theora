package engine

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) bindTaskInputs(spec *agent.Spec, runID int64) {
	spec.TaskInputs = func(ctx context.Context) ([]agent.TaskInput, error) {
		inputs, err := e.deps.Store.PendingTaskInputs(ctx, runID)
		if err != nil {
			return nil, err
		}
		out := make([]agent.TaskInput, len(inputs))
		for i, input := range inputs {
			out[i] = agent.TaskInput{ID: input.ID, Kind: input.Kind, Body: input.Body}
		}
		return out, nil
	}
	spec.TaskRequest = func(ctx context.Context, payload json.RawMessage, ids []int64) error {
		err := e.deps.Store.AppendTaskRequest(ctx, runID, string(payload), ids, e.deps.Clock.Now())
		if errors.Is(err, store.ErrTaskInputStopped) {
			return &agent.RunError{Failure: "interrupted", Cause: err}
		}
		return err
	}
}
