package engine

import (
	"context"
	"fmt"
	"regexp"
	"strconv"

	"github.com/almightie0214/igor-theora/core/agent"
)

func (e *Engine) advisorOutput(ctx context.Context, a *attemptState, id int64, request agent.AdviceRequest, callID string) (string, error) {
	parts := regexp.MustCompile(`^gate-([0-9]+)-[0-9]+$`).FindStringSubmatch(callID)
	if request.Kind != "failure" || parts == nil {
		return e.deps.Store.RunToolOutput(ctx, id, callID)
	}
	runID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return "", fmt.Errorf("unknown advisor call_id %q", callID)
	}
	task, err := e.deps.Store.Task(ctx, ref(a.task))
	if err != nil {
		return "", err
	}
	source, eligible, err := e.attemptAdviceSource(ctx, task, a.runID)
	if err != nil {
		return "", err
	}
	if !eligible {
		return "", fmt.Errorf("advisor source is not an attempt-ending failure")
	}
	runs, err := e.deps.Store.Runs(ctx, ref(task), &source.Attempt)
	if err != nil {
		return "", err
	}
	run := runByID(runs, runID)
	// Candidate checks fail inside the review stage, so the source run's own output is eligible as well as a gate run.
	if runByID(runs, source.ID) == nil || run == nil || run.ParentRun != 0 || run.FinishedAt.IsZero() || (run.ID != source.ID && run.Stage != "gate") {
		return "", fmt.Errorf("unknown advisor call_id %q", callID)
	}
	return e.deps.Store.ToolOutput(ctx, ref(task), callID)
}
