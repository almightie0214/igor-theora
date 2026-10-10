package release

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

func (rn *Runner) noteValidated(ctx context.Context, r *Run) error {
	data, err := json.Marshal(map[string]any{"land_validated": r.Result})
	if err != nil {
		return err
	}
	return rn.Store.AppendEvent(ctx, r.RunID, "note", string(data), rn.Clock.Now())
}

// finishPushed completes a verified landing whose remote mutation outlived its
// process. An open PR is not required: GitHub may already have marked it merged.
// Only the exact durably validated Goal head can take this path.
func (rn *Runner) finishPushed(ctx context.Context, r *Run, remote string) (bool, error) {
	prior, value, err := rn.pushedHead(ctx, r)
	if err != nil || value == nil {
		return false, err
	}
	fetched, err := rn.Git.Fetch(ctx, remote, rn.Branch)
	if err := rn.records(ctx, r, []gitops.CommandResult{fetched}, err, true); err != nil {
		return false, err
	}
	target := remote + "/" + rn.Branch
	main, _, err := rn.Git.MergeBase(ctx, target, target)
	if err != nil {
		return false, gitFailure(err)
	}
	included, err := rn.Git.IsAncestor(ctx, value.Head, main)
	if err != nil || !included {
		return false, gitFailure(err)
	}
	r.Base, r.Result = prior.BaseCommit, value
	if err := rn.Store.SetLandCommits(ctx, r.RunID, r.Base, r.Candidate); err != nil {
		return false, err
	}
	in, _, err := rn.input(ctx, r, remote)
	if err != nil {
		return false, err
	}
	if err := rn.noteStep(ctx, r.RunID, "merge"); err != nil {
		return false, err
	}
	review := agent.Review{Verdict: "pass", Findings: value.Findings, Summary: "Validated head is already on remote main"}
	return true, rn.landed(ctx, r, remote, in, review)
}

func validatedFor(v *Result, r *Run) bool {
	return v != nil && v.Goal == r.Task.GoalID && v.PR == r.Result.PR && v.Head == r.Candidate && v.Gate == "pass" && v.Verdict != nil && *v.Verdict == "pass" && v.Needs == "" && !releaseHasBlocking(v.Findings)
}

func (rn *Runner) pushedHead(ctx context.Context, r *Run) (store.Run, *Result, error) {
	before := r.RunID
	for {
		prior, err := rn.Store.PriorLandRun(ctx, before, r.Task.GoalID)
		if errors.Is(err, store.ErrRunNotFound) {
			return store.Run{}, nil, nil
		}
		if err != nil {
			return store.Run{}, nil, err
		}
		before = prior.ID
		events, err := rn.Store.Events(ctx, prior.ID)
		if err != nil {
			return store.Run{}, nil, err
		}
		for i := len(events) - 1; i >= 0; i-- {
			if events[i].Kind != "note" {
				continue
			}
			var note struct {
				Validated *Result `json:"land_validated"`
			}
			if err := json.Unmarshal([]byte(events[i].Payload), &note); err != nil {
				return store.Run{}, nil, err
			}
			v := note.Validated
			if validatedFor(v, r) {
				return prior, v, nil
			}
		}
	}
}
