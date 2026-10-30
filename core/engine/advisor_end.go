package engine

import (
	"context"
	"encoding/json"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) closeAdvisorError(parent context.Context, id, request int64, result agent.Result, cause error) error {
	kind := graph.InternalError
	if choiceInterrupted(parent, cause) {
		kind = graph.Interrupted
	}
	data, err := json.Marshal(map[string]any{"request_id": request, "error": cutRunes(cause.Error(), 2000)})
	if err != nil {
		return err
	}
	ctx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
	defer cancel()
	return workerError(e.deps.Store.FailAdvisor(ctx, id, kind, string(data), store.Usage{Input: result.Usage.Input, Output: result.Usage.Output, CachedInput: result.Usage.CachedInput}, e.deps.Clock.Now()))
}
