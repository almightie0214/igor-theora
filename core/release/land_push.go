package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (rn *Runner) noteValidated(ctx context.Context, r *Run) error {
	card, err := rn.Store.Goal(ctx, r.Task.GoalID)
	if err != nil {
		return err
	}
	if err := rn.designInput(ctx, r, card.Design); err != nil {
		return err
	}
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
	fetched, err := rn.Git.Fetch(ctx, remote, rn.Branch)
	if err := rn.records(ctx, r, []gitops.CommandResult{fetched}, err, true); err != nil {
		return false, err
	}
	target := remote + "/" + rn.Branch
	main, _, err := rn.Git.MergeBase(ctx, target, target)
	if err != nil {
		return false, gitFailure(err)
	}
	prior, value, err := rn.pushedHead(ctx, r, main)
	if err != nil || value == nil {
		return false, err
	}
	r.Base = prior.BaseCommit
	in, _, err := rn.input(ctx, r, remote)
	if err != nil {
		return false, err
	}
	if value.Head != r.Candidate || value.Design != in.Goals[0].Goal.Design {
		// A new head or original card snapshot needs normal gate and review,
		// even when only line endings changed and Git retained the same head.
		r.PastHead = value.Head
		return false, nil
	}
	in.GateSkipped = value.Gate == "skipped"
	if !in.GateSkipped {
		in.Gate, in.GateOutput, err = rn.validatedGate(ctx, prior, r.RunID, value.Head)
		if err != nil {
			return false, err
		}
	}
	r.GateOutput = in.GateOutput
	r.Result = value
	in.RemoteCommit = value.Main
	if err := rn.Store.SetLandCommits(ctx, r.RunID, r.Base, r.Candidate); err != nil {
		return false, err
	}
	if err := rn.noteStep(ctx, r.RunID, "merge"); err != nil {
		return false, err
	}
	review := agent.Review{Verdict: "pass", Findings: value.Findings, Summary: "Validated head is already on remote main"}
	return true, rn.landed(ctx, r, remote, in, review)
}

// validatedGate reads the gate evidence from the selected land run, not from a
// later attempt or a Task gate that happened to check the same commit.
func (rn *Runner) validatedGate(ctx context.Context, prior store.Run, before int64, head string) (gate.Report, string, error) {
	runs, err := rn.Store.Runs(ctx, graph.TaskRef{GoalID: prior.GoalID, ID: prior.TaskID}, &prior.Attempt)
	if err != nil {
		return gate.Report{}, "", err
	}
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.ID <= prior.ID || run.ID >= before || run.Stage != "gate" || run.Round != prior.Round || run.Worktree != prior.Worktree || run.CandidateCommit != head {
			continue
		}
		var value struct {
			Passed   bool   `json:"passed"`
			Output   string `json:"output"`
			Commands []struct {
				Argv     []string `json:"argv"`
				ExitCode int      `json:"exit_code"`
			} `json:"commands"`
		}
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return gate.Report{}, "", fmt.Errorf("read validated gate run %d: %w", run.ID, err)
		}
		if run.Status != "succeeded" || !value.Passed {
			return gate.Report{}, "", fmt.Errorf("validated gate run %d did not pass", run.ID)
		}
		report := gate.Report{Passed: value.Passed}
		for _, command := range value.Commands {
			if command.ExitCode != 0 {
				return gate.Report{}, "", fmt.Errorf("validated gate run %d has a failed command", run.ID)
			}
			report.Commands = append(report.Commands, gate.CommandResult{Argv: command.Argv, ExitCode: command.ExitCode})
		}
		return report, value.Output, nil
	}
	return gate.Report{}, "", fmt.Errorf("gate evidence missing for validated land run %d", prior.ID)
}

func validatedFor(v *Result, r *Run, head string) bool {
	return v != nil && v.Goal == r.Task.GoalID && v.PR == r.Result.PR && v.PR > 0 && v.Head == head && head != "" && (v.Gate == "pass" || v.Gate == "skipped") && v.Verdict != nil && *v.Verdict == "pass" && v.Needs == "" && !releaseHasBlocking(v.Findings)
}

func (rn *Runner) pushedHead(ctx context.Context, r *Run, main string) (store.Run, *Result, error) {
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
			if v == nil || !validatedFor(v, r, v.Head) {
				continue
			}
			included, err := rn.Git.IsAncestor(ctx, v.Head, main)
			if err != nil {
				return store.Run{}, nil, gitFailure(err)
			}
			if included {
				return prior, v, nil
			}
		}
	}
}
