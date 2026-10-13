package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
)

func (e *Engine) maestroBudgetHistory(ctx context.Context, task graph.Task, in *agent.MaestroPacketInput) error {
	if !strings.HasPrefix(task.BlockedReason, "budget_exhausted: ") {
		return nil
	}
	observations, err := e.budgetObservations(ctx, task)
	in.History += observations
	return err
}

func (e *Engine) budgetObservations(ctx context.Context, task graph.Task) (string, error) {
	runs, err := e.runsAfterRetry(ctx, task)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	previous := 0
	for _, run := range runs {
		if run.Stage != "implement" || run.Attempt != task.Attempt {
			continue
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return "", err
		}
		var value struct {
			Bytes *int `json:"salvage_bytes"`
		}
		_ = json.Unmarshal([]byte(run.Result), &value)
		fmt.Fprintf(&b, "run %d round=%d input=%d cached=%d output=%d duration=%s", run.ID, run.Round, run.Usage.Input, run.Usage.CachedInput, run.Usage.Output, run.FinishedAt.Sub(run.StartedAt))
		if value.Bytes != nil {
			fmt.Fprintf(&b, " salvage_bytes=%d change=%+d", *value.Bytes, *value.Bytes-previous)
			previous = *value.Bytes
		}
		b.WriteByte('\n')
		last := ""
		for _, event := range events {
			if event.Kind == agent.ToolCall {
				var call struct {
					Name      string
					Arguments string
				}
				if json.Unmarshal([]byte(event.Payload), &call) == nil {
					last = fmt.Sprintf("last tool: %s %s", call.Name, call.Arguments)
				}
			}
			var note budgetNote
			if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Grant != nil {
				fmt.Fprintf(&b, "budget_grant: %s — %s\n", note.Grant.By, note.Grant.Reason)
			}
		}
		if last != "" {
			b.WriteString(last + "\n")
		}
	}
	return b.String(), nil
}
