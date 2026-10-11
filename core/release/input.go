package release

import (
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
)

func (rn *Runner) input(ctx context.Context, r *Run, remote string) (Input, string, error) {
	in := Input{Head: r.Candidate, ReleaseBranch: rn.Branch, Remote: remote, Branch: "goal/" + r.Task.GoalID, RemoteCommit: r.Result.Main}
	goal, err := rn.Store.Goal(ctx, r.Task.GoalID)
	if err != nil {
		return in, "", err
	}
	in.PR, r.Result.PR = goal.PR, goal.PR
	tasks, err := rn.Store.Tasks(ctx, goal.ID)
	if err != nil {
		return in, "", err
	}
	in.Goals = []Goal{{Goal: goal, Tasks: tasks}}
	rows, err := rn.Store.Usage(ctx, goal.ID)
	if err != nil {
		return in, "", err
	}
	for _, row := range rows {
		if row.ID == goal.ID {
			in.Goals[0].Usage = row
			break
		}
	}
	stat, err := rn.Git.DiffStat(ctx, r.Base, r.Candidate)
	in.DiffStat = string(stat)
	return in, goal.Title, gitFailure(err)
}
func (rn *Runner) prior(ctx context.Context, current int64, in *Input) error {
	values, err := rn.landHistory(ctx, in.Goals[0].Goal.ID, current)
	if err != nil {
		return err
	}
	for _, prior := range values {
		// A completed empty review ends the search. A synthetic pass or a
		// sync/gate/early-stop record does not replace the last actual review.
		if prior.LastReview != nil {
			prior.Findings = prior.LastReview.Findings
		} else if prior.ReviewSkipped || (prior.Verdict == nil && len(prior.Findings) == 0) {
			continue
		}
		in.PriorFindings = prior.Findings
		if len(prior.Findings) == 0 || prior.AddedTask == "" {
			return nil
		}
		return rn.priorClaims(ctx, in, prior.AddedTask)
	}
	return nil
}

func (rn *Runner) priorClaims(ctx context.Context, in *Input, taskID string) error {
	task, err := rn.Store.Task(ctx, graph.TaskRef{GoalID: in.Goals[0].Goal.ID, ID: taskID})
	if err != nil {
		return err
	}
	runs, err := rn.Store.Runs(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, &task.Attempt)
	if err != nil {
		return err
	}
	for _, run := range runs {
		if run.Stage != "implement" || run.Status != "succeeded" {
			continue
		}
		var claim agent.Submit
		if err := json.Unmarshal([]byte(run.Result), &claim); err != nil {
			return err
		}
		data, err := json.Marshal(claim.Dispositions)
		if err != nil {
			return err
		}
		in.ImplementerClaims = append(in.ImplementerClaims, claim.Summary+"\nDispositions: "+string(data))
	}
	return nil
}
