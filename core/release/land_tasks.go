package release

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (rn *Runner) landHistory(ctx context.Context, goal string, before int64) ([]Result, error) {
	var values []Result
	for {
		run, err := rn.Store.PriorLandRun(ctx, before, goal)
		if errors.Is(err, store.ErrRunNotFound) {
			return values, nil
		}
		if err != nil {
			return nil, err
		}
		before = run.ID
		if run.Result == "" {
			continue
		}
		var value Result
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
}

func (rn *Runner) goalReview(ctx context.Context, r *Run, in *Input) (agent.Review, error) {
	r.Result.ReviewSkipped = false
	values, err := rn.landHistory(ctx, r.Task.GoalID, r.RunID)
	if err != nil {
		return agent.Review{}, err
	}
	syncTasks := map[string]bool{}
	reviewed := r.Result.ReviewedHead
	reviewedDesign := r.Result.Design
	for _, value := range values {
		if value.Needs == "sync" && value.AddedTask != "" {
			syncTasks[value.AddedTask] = true
		}
		if reviewed == "" {
			reviewed = value.ReviewedHead
			if reviewed == "" && value.Verdict != nil && *value.Verdict == "pass" {
				reviewed = value.Head
			}
			reviewedDesign = value.Design
		}
	}
	needed, err := rn.needsReview(ctx, in.Goals[0].Tasks, syncTasks, reviewed)
	if err != nil {
		return agent.Review{}, err
	}
	if !needed && reviewedDesign == r.Result.Design {
		r.Result.ReviewSkipped = true
		return agent.Review{Verdict: "pass", Findings: []agent.Finding{}, Summary: "Only main synchronization since Goal review pass"}, nil
	}
	review, err := rn.review(ctx, r, in)
	if err == nil && review.Verdict == "pass" && !releaseHasBlocking(review.Findings) {
		r.Result.ReviewedHead = r.Candidate
	}
	return review, err
}

func (rn *Runner) needsReview(ctx context.Context, tasks []graph.Task, syncTasks map[string]bool, reviewed string) (bool, error) {
	for _, task := range tasks {
		if syncTasks[task.ID] {
			continue
		}
		if reviewed == "" {
			return true, nil
		}
		included, err := rn.Git.IsAncestor(ctx, task.MergedCommit, reviewed)
		if err != nil {
			return false, err
		}
		if !included {
			return true, nil
		}
	}
	return false, nil
}

func (rn *Runner) atFixLimit(ctx context.Context, goal, head string) (bool, error) {
	values, err := rn.landHistory(ctx, goal, 1<<63-1)
	if err != nil {
		return false, err
	}
	if len(values) == 0 {
		return false, nil
	}
	return (values[0].FixLimit || values[0].EmptyTouches) && values[0].Head == head, nil
}
