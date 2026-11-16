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
)

type reviewTreeChanged struct{ Paths []string }

func (err *reviewTreeChanged) Error() string {
	return fmt.Sprintf("review changed worktree: %s", strings.Join(err.Paths, ", "))
}

// The final cause owns serialization: cancellation may replace the guard error.
func reviewTreeResult(data []byte, cause error) ([]byte, error) {
	var changed *reviewTreeChanged
	if failure(cause) != graph.ToolDenied || !errors.As(cause, &changed) {
		return data, nil
	}
	return json.Marshal(struct {
		Paths []string `json:"tree_changed"`
	}{changed.Paths})
}

func (e *Engine) reviewTreeContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
}

func (e *Engine) guardReviewTree(parent context.Context, a *attemptState, result agent.Result, runErr error) error {
	if !result.BrowserServed {
		return runErr
	}
	ctx, cancel := e.reviewTreeContext(parent)
	defer cancel()
	var paths []string
	var err error
	if a.stage == "goal_review" {
		paths, err = e.deps.Git.TreeChanges(ctx, a.worktree, a.candidate)
	} else {
		paths, err = e.deps.Git.RestoreTree(ctx, a.worktree, a.candidate)
	}
	if err != nil {
		return err
	}
	if failure(runErr) == graph.Interrupted || len(paths) == 0 {
		return runErr
	}
	return &agent.RunError{Failure: string(graph.ToolDenied), Cause: &reviewTreeChanged{Paths: paths}}
}
