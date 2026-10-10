package engine

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/release"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) releaseInput(ctx context.Context, a *attemptState, remote string) (release.Input, string, error) {
	target := remote + "/" + e.deps.ReleaseBranch
	in := release.Input{Head: a.candidate, ReleaseBranch: e.deps.ReleaseBranch, Remote: remote, Branch: e.deps.Branch}
	// merge-base(target,target) resolves the remote-tracking ref without touching
	// a local release branch or assuming its tip equals the comparison base.
	var err error
	in.RemoteCommit, _, err = e.deps.Git.MergeBase(ctx, target, target)
	if err != nil {
		return in, "", err
	}
	commits, _, err := e.deps.Git.RevList(ctx, target, a.candidate)
	if err != nil {
		return in, "", err
	}
	included := make(map[string]bool, len(commits))
	for _, commit := range commits {
		included[commit] = true
	}
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return in, "", err
	}
	usage, err := e.deps.Store.Usage(ctx, "")
	if err != nil {
		return in, "", err
	}
	title := ""
	for _, goal := range goals {
		if goal.ID == a.task.GoalID {
			title = goal.Title
		}
		tasks, err := e.deps.Store.Tasks(ctx, goal.ID)
		if err != nil {
			return in, "", err
		}
		part := release.Goal{Goal: goal}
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
	stat, err := e.deps.Git.DiffStat(ctx, a.base, a.candidate)
	in.DiffStat = string(stat)
	return in, title, err
}

func (e *Engine) releasePrior(ctx context.Context, current int64, in *release.Input) error {
	run, err := e.deps.Store.PriorReleaseRun(ctx, current, in.PR)
	if errors.Is(err, store.ErrRunNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var prior releaseResult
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
	tasks, err := e.deps.Store.Tasks(ctx, prior.FixGoal)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		runs, err := e.deps.Store.Runs(ctx, ref(task), nil)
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
