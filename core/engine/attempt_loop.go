package engine

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type reviewLineage struct {
	runID        int64
	findings     []agent.Finding
	dispositions []agent.Disposition
}

// Runs are in Store.Runs order for the current execution. A nonzero cutoff excludes that row and later rows.
func readReviewLineage(runs []store.Run, before int64) (reviewLineage, error) {
	var lineage reviewLineage
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if before != 0 && run.ID >= before || !store.AttemptExecutionRoot(run) {
			continue
		}
		switch run.Stage {
		case "implement":
			if run.Status != "succeeded" || len(lineage.dispositions) != 0 {
				continue
			}
			var value attemptRunResult
			if err := json.Unmarshal(normalizeResult(run.Result), &value); err != nil {
				return reviewLineage{}, fmt.Errorf("decode implement run %d: %w", run.ID, err)
			}
			lineage.dispositions = value.Dispositions
		case "review":
			verdict := acceptedReviewVerdict(run)
			if verdict == "" {
				continue
			}
			var value attemptRunResult
			if err := json.Unmarshal(normalizeResult(run.Result), &value); err != nil {
				return reviewLineage{}, fmt.Errorf("decode review run %d: %w", run.ID, err)
			}
			if value.Verdict == verdict {
				lineage.runID, lineage.findings = run.ID, value.Findings
				return lineage, nil
			}
		}
	}
	return lineage, nil
}

func acceptedReviewVerdict(run store.Run) string {
	switch {
	case run.Status == "succeeded":
		return "pass"
	case run.Status == "failed" && run.Failure == graph.ReviewRejected:
		return "changes_requested"
	default:
		return ""
	}
}

func (e *Engine) attemptReviewLineage(ctx context.Context, task graph.Task, runs []store.Run, before int64) (reviewLineage, error) {
	lineage, err := readReviewLineage(runs, before)
	if err != nil || lineage.runID != 0 {
		return lineage, err
	}
	// The initial Goal fix answers the Goal review until the first Task verdict, even if candidate checks delayed it.
	value, err := e.taskGoalReview(ctx, task)
	if value != nil && value.Needs == "fix" {
		lineage.findings = value.Findings
	}
	return lineage, err
}

func (e *Engine) reviewPriorPacket(ctx context.Context, a *attemptState) error {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return err
	}
	lineage, err := e.attemptReviewLineage(ctx, a.task, runs, a.runID)
	if err != nil {
		return err
	}
	a.packet.PriorFindings, a.packet.Dispositions = lineage.findings, nil
	if len(lineage.findings) > 0 {
		a.packet.Dispositions = lineage.dispositions
	}
	return nil
}
