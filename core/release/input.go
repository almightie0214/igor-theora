package release

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (rn *Runner) input(ctx context.Context, r *Run, remote string) (Input, string, error) {
	target := remote + "/" + rn.ReleaseBranch
	in := Input{Head: r.Candidate, ReleaseBranch: rn.ReleaseBranch, Remote: remote, Branch: rn.Branch}
	// merge-base(target,target) resolves the remote-tracking ref without touching
	// a local release branch or assuming its tip equals the comparison base.
	var err error
	in.RemoteCommit, _, err = rn.Git.MergeBase(ctx, target, target)
	if err != nil {
		return in, "", err
	}
	commits, _, err := rn.Git.RevList(ctx, target, r.Candidate)
	if err != nil {
		return in, "", err
	}
	included := make(map[string]bool, len(commits))
	for _, commit := range commits {
		included[commit] = true
	}
	goals, err := rn.Store.Goals(ctx)
	if err != nil {
		return in, "", err
	}
	usage, err := rn.Store.Usage(ctx, "")
	if err != nil {
		return in, "", err
	}
	title := ""
	for _, goal := range goals {
		if goal.ID == r.Task.GoalID {
			title = goal.Title
		}
		tasks, err := rn.Store.Tasks(ctx, goal.ID)
		if err != nil {
			return in, "", err
		}
		part := Goal{Goal: goal}
		for _, task := range tasks {
			if included[task.MergedCommit] {
				part.Tasks = append(part.Tasks, task)
			}
		}
		if len(part.Tasks) == 0 {
			continue
		}
		for _, row := range usage {
			if row.ID == goal.ID {
				part.Usage = row
				break
			}
		}
		in.Goals = append(in.Goals, part)
	}
	stat, err := rn.Git.DiffStat(ctx, r.Base, r.Candidate)
	in.DiffStat = string(stat)
	return in, title, err
}

func (rn *Runner) prior(ctx context.Context, current int64, in *Input) error {
	run, err := rn.Store.PriorReleaseRun(ctx, current, in.PR)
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
	if prior.Verdict == nil || *prior.Verdict != "changes_requested" {
		return nil
	}
	in.PriorFindings = prior.Findings
	if prior.FixGoal == "" {
		return nil
	}
	tasks, err := rn.Store.Tasks(ctx, prior.FixGoal)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		runs, err := rn.Store.Runs(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, nil)
		if err != nil {
			return err
		}
		for _, run := range runs {
			var submit agent.Submit
			if run.Stage == "implement" && json.Unmarshal([]byte(run.Result), &submit) == nil && submit.Summary != "" {
				in.ImplementerClaims = append(in.ImplementerClaims, submit.Summary)
			}
		}
	}
	return nil
}
