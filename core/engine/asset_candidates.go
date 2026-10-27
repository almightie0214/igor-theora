package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/config"
)

// A parent's execution series shares one owner; lane runs always have their own owner.
func (e *Engine) bindAssets(ctx context.Context, spec *agent.Spec, a *attemptState, laneID int64) {
	owner := laneID
	if owner == 0 {
		owner = a.runID
		runs, err := e.runsAfterRetry(ctx, a.task)
		if err != nil {
			return
		}
		for _, run := range currentAttemptRuns(runs, a.task.Attempt) {
			if run.Stage == "implement" {
				owner = run.ID
				break
			}
		}
	}
	if owner <= 0 || a.task.Attempt <= 0 {
		return
	}
	home, err := config.HomeDir()
	if err != nil {
		return
	}
	spec.AssetHome = home
	spec.AssetRoot = filepath.Join(e.deps.ProjectPath, ".theora", "agent-assets", a.task.GoalID, a.task.ID, fmt.Sprintf("a%d", a.task.Attempt), strconv.FormatInt(owner, 10))
}
