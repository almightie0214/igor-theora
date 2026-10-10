package release

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/core/store"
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
	run, err := rn.Store.PriorLandRun(ctx, current, in.Goals[0].Goal.ID)
	if errors.Is(err, store.ErrRunNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var prior Result
	if err := json.Unmarshal([]byte(run.Result), &prior); err != nil {
		return err
	}
	in.PriorFindings = prior.Findings
	return nil
}
