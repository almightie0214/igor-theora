package release

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type Run struct {
	Task                                graph.Task
	Round                               int
	RunID                               int64
	Worktree, Base, Candidate, PastHead string
	Result                              *Result
	Usage                               store.Usage
	GateOutput                          string
	PriorFindings                       int
}
type Result struct {
	// Historical release views still decode these until land-console replaces them.
	URL              string               `json:"url,omitempty"`
	FixGoal          string               `json:"fix_goal,omitempty"`
	HeadMoved        bool                 `json:"head_moved,omitempty"`
	FixLimit         bool                 `json:"fix_limit,omitempty"`
	EmptyTouches     bool                 `json:"empty_touches,omitempty"`
	NothingToRelease bool                 `json:"nothing_to_release,omitempty"`
	Goal             string               `json:"goal"`
	Design           string               `json:"design"`
	PR               int                  `json:"pr"`
	Main             string               `json:"main"`
	Head             string               `json:"head"`
	Synced           bool                 `json:"synced"`
	Gate             string               `json:"gate"`
	Verdict          *string              `json:"verdict"`
	Findings         []agent.Finding      `json:"findings"`
	Prior            []agent.PriorFinding `json:"prior"`
	AddedTask        string               `json:"added_task"`
	MergedCommit     string               `json:"merged_commit"`
	Needs            string               `json:"needs,omitempty"`
	Files            []string             `json:"files,omitempty"`
	ReviewedHead     string               `json:"reviewed_head,omitempty"`
	ReviewSkipped    bool                 `json:"review_skipped,omitempty"`
	// LastReview survives sync/gate retries; synthetic passes never replace it.
	LastReview *agent.Review `json:"last_review,omitempty"`
}

func (rn *Runner) Release(ctx context.Context, t Target, started func(int64)) error {
	rn.Publish(ctx)
	// A failed local advance must not hold up remote Goal landings.
	rn.advanceLocal(ctx)
	if t.Head == "" {
		return nil
	}
	count, err := rn.Store.CountLandRuns(ctx, graph.TaskRef{GoalID: t.Task.GoalID, ID: t.Task.ID})
	if err != nil {
		return err
	}
	goal, err := rn.Store.Goal(ctx, t.Task.GoalID)
	if err != nil {
		return err
	}
	if goal.PR == 0 {
		return nil
	} // Retry publication on the next worker tick.
	r := &Run{Task: t.Task, Round: count + 1, Candidate: t.Head, Worktree: rn.Path(), Result: &Result{Goal: t.Task.GoalID, PR: goal.PR, Head: t.Head}}
	r.RunID, err = rn.Store.StartRun(ctx, store.Run{GoalID: t.Task.GoalID, TaskID: t.Task.ID, Attempt: t.Task.Attempt, Round: r.Round, Stage: "land", CandidateCommit: t.Head, Worktree: r.Worktree, StartedAt: rn.Clock.Now()})
	if err != nil {
		return err
	}
	started(r.RunID)
	err = rn.steps(ctx, r)
	if ctx.Err() != nil {
		err = &agent.RunError{Failure: string(graph.Interrupted), Cause: ctx.Err()}
	}
	writeCtx, cancel := rn.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	return errors.Join(rn.Host.Finish(writeCtx, r, err), rn.Host.RemoveTree(writeCtx, r.Worktree))
}

func (rn *Runner) steps(ctx context.Context, r *Run) error {
	remote, ok, err := rn.Git.Upstream(ctx, rn.Branch)
	if err != nil || !ok {
		return &agent.RunError{Failure: "release_failed", Cause: err}
	}
	if done, err := rn.finishPushed(ctx, r, remote); err != nil || done {
		return err
	}
	for tries := 0; tries < 4; tries++ {
		r.Result.Gate, r.Result.Verdict, r.Result.Findings, r.Result.Prior = "", nil, nil, nil
		r.Result.ReviewSkipped = false
		if err := rn.sync(ctx, r, remote); err != nil {
			return err
		}
		if r.Result.Needs != "" {
			return nil
		}
		in, review, err := rn.validate(ctx, r, remote)
		if err != nil {
			return err
		}
		if r.Result.Needs != "" {
			return nil
		}
		// Persist the exact gate/review-approved head before the remote mutation.
		// The process may stop after the server accepts it but before landed_commit.
		if err := rn.noteValidated(ctx, r); err != nil {
			return err
		}
		err = rn.Git.PushCommit(ctx, remote, r.Candidate, rn.Branch)
		record := gitops.CommandResult{Argv: []string{"git", "push", "--", remote, r.Candidate + ":refs/heads/" + rn.Branch}, ExitCode: commandExit(err)}
		if recErr := rn.records(ctx, r, []gitops.CommandResult{record}, nil, true); recErr != nil {
			return recErr
		}
		if err == nil {
			return rn.landed(ctx, r, remote, in, review)
		}
		changed, checkErr := rn.mainChanged(ctx, r, remote)
		if checkErr != nil {
			return checkErr
		}
		if !changed {
			return &agent.RunError{Failure: "release_failed", Cause: err}
		}
	}
	return &agent.RunError{Failure: "release_failed"}
}
func (rn *Runner) mainChanged(ctx context.Context, r *Run, remote string) (bool, error) {
	fetched, err := rn.Git.Fetch(ctx, remote, rn.Branch)
	if err := rn.records(ctx, r, []gitops.CommandResult{fetched}, err, true); err != nil {
		return false, err
	}
	target := remote + "/" + rn.Branch
	main, _, err := rn.Git.MergeBase(ctx, target, target)
	return main != r.Result.Main, gitFailure(err)
}
func (rn *Runner) validate(ctx context.Context, r *Run, remote string) (Input, agent.Review, error) {
	in, _, err := rn.input(ctx, r, remote)
	if err != nil {
		return in, agent.Review{}, err
	}
	if err := rn.designInput(ctx, r, in.Goals[0].Goal.Design); err != nil {
		return in, agent.Review{}, err
	}
	report, output, err := rn.gate(ctx, r)
	if err != nil {
		return in, agent.Review{}, err
	}
	in.Gate, in.GateOutput, r.GateOutput = report, output, output
	in.GateSkipped = rn.SkipGate
	r.Result.Gate = "skipped"
	if !in.GateSkipped {
		r.Result.Gate = "fail"
		if !report.Passed {
			r.Result.Needs = "fix"
			return in, agent.Review{}, nil
		}
		r.Result.Gate = "pass"
	}
	draft, err := rn.pr(ctx, r, &in)
	if err != nil {
		return in, agent.Review{}, err
	}
	review, err := rn.goalReview(ctx, r, &in)
	if err != nil {
		return in, review, err
	}
	r.Result.Verdict, r.Result.Findings, r.Result.Prior = &review.Verdict, review.Findings, review.Prior
	if !r.Result.ReviewSkipped {
		r.Result.LastReview = &review
	}
	if review.Verdict != "pass" || releaseHasBlocking(review.Findings) {
		r.Result.Needs = "fix"
		return in, review, nil
	}
	if err := rn.noteStep(ctx, r.RunID, "merge"); err != nil {
		return in, review, err
	}
	if draft {
		records, err := rn.Hosting.ReadyPR(ctx, in.PR)
		if err := rn.records(ctx, r, records, err, false); err != nil {
			return in, review, err
		}
	}
	return in, review, nil
}

func (rn *Runner) sync(ctx context.Context, r *Run, remote string) error {
	if err := rn.noteStep(ctx, r.RunID, "sync"); err != nil {
		return err
	}
	fetched, err := rn.Git.Fetch(ctx, remote, rn.Branch)
	if err := rn.records(ctx, r, []gitops.CommandResult{fetched}, err, true); err != nil {
		return err
	}
	target := remote + "/" + rn.Branch
	main, _, err := rn.Git.MergeBase(ctx, target, target)
	if err != nil {
		return gitFailure(err)
	}
	r.Result.Main = main
	contains, err := rn.Git.IsAncestor(ctx, main, r.Candidate)
	if err != nil {
		return gitFailure(err)
	}
	if !contains {
		head, err := rn.Host.Sync(ctx, r.Task.GoalID, r.Candidate, main)
		var conflict *gitops.ErrMergeConflict
		if errors.As(err, &conflict) {
			r.Result.Needs, r.Result.Files = "sync", conflict.Files
			return nil
		}
		if err != nil {
			return gitFailure(err)
		}
		r.Candidate, r.Result.Head, r.Result.Synced = head, head, true
		err = rn.Git.Push(ctx, remote, "goal/"+r.Task.GoalID)
		rn.Host.PushState(err != nil)
		record := gitops.CommandResult{Argv: []string{"git", "push", "--", remote, "goal/" + r.Task.GoalID}, ExitCode: commandExit(err)}
		if err := rn.records(ctx, r, []gitops.CommandResult{record}, err, true); err != nil {
			return err
		}
	}
	r.Base, _, err = rn.Git.MergeBase(ctx, main, r.Candidate)
	if err != nil {
		return gitFailure(err)
	}
	return rn.Store.SetLandCommits(ctx, r.RunID, r.Base, r.Candidate)
}

func (rn *Runner) gate(ctx context.Context, r *Run) (gate.Report, string, error) {
	note := `{"land_step":"gate"}`
	if rn.SkipGate {
		note = `{"land_step":"gate","skipped":true}`
	}
	if err := rn.Store.AppendEvent(ctx, r.RunID, "note", note, rn.Clock.Now()); err != nil {
		return gate.Report{}, "", err
	}
	if err := rn.Host.RemoveTree(ctx, r.Worktree); err != nil {
		return gate.Report{}, "", gitFailure(err)
	}
	if err := rn.Git.AddWorktree(ctx, r.Worktree, "", r.Candidate); err != nil {
		return gate.Report{}, "", gitFailure(err)
	}
	if rn.SkipGate {
		return gate.Report{}, "", nil
	}
	return rn.Host.Gate(ctx, r)
}
func (rn *Runner) review(ctx context.Context, r *Run, in *Input) (agent.Review, error) {
	if err := rn.prior(ctx, r.RunID, in); err != nil {
		return agent.Review{}, err
	}
	if err := rn.noteStep(ctx, r.RunID, "review"); err != nil {
		return agent.Review{}, err
	}
	r.PriorFindings = len(in.PriorFindings)
	review, usage, err := rn.Host.Review(ctx, r, Packet(*in))
	r.Usage.Input += usage.Input
	r.Usage.Output += usage.Output
	r.Usage.CachedInput += usage.CachedInput
	return review, err
}
func (rn *Runner) noteStep(ctx context.Context, id int64, step string) error {
	return rn.Store.AppendEvent(ctx, id, "note", `{"land_step":"`+step+`"}`, rn.Clock.Now())
}
func (rn *Runner) pr(ctx context.Context, r *Run, in *Input) (bool, error) {
	goal, err := rn.Store.Goal(ctx, r.Task.GoalID)
	if err != nil {
		return false, err
	}
	in.PR, r.Result.PR = goal.PR, goal.PR
	if goal.PR == 0 {
		return false, nil
	} // Publication is owned by land-publish.
	n, url, draft, found, records, err := rn.Hosting.OpenPR(ctx, rn.Branch, "goal/"+goal.ID)
	if err := rn.records(ctx, r, records, err, false); err != nil {
		return false, err
	}
	if !found && r.PastHead != "" {
		state, records, err := rn.Hosting.PRState(ctx, goal.PR)
		if err := rn.records(ctx, r, records, err, false); err != nil {
			return false, err
		}
		n, found = goal.PR, state == "MERGED"
	}
	if !found || n != goal.PR {
		return false, &agent.RunError{Failure: "release_failed"}
	}
	in.URL = url
	return draft, nil
}
func (rn *Runner) landed(ctx context.Context, r *Run, remote string, in Input, review agent.Review) error {
	if err := rn.Store.MarkGoalLanded(ctx, r.Task.GoalID, r.Candidate, r.Result.Design); err != nil {
		return errors.Join(designChanged(), err)
	}
	r.Result.MergedCommit = r.Candidate
	if r.Result.PR != 0 {
		if err := rn.checkPRState(ctx, r); err != nil {
			return err
		}
	}
	rn.advanceLocal(ctx)
	if err := rn.Host.DeleteBranch(ctx, remote, r.Task.GoalID, r.Candidate); err != nil {
		rn.Logger.Warn("Goal branch not deleted", "goal", r.Task.GoalID, "reason", err.Error())
	}
	if in.PR != 0 {
		path, remove, err := body(Comment(in, review, false))
		if err != nil {
			return err
		}
		defer remove()
		records, err := rn.Hosting.CommentPR(ctx, in.PR, path)
		if recErr := rn.records(ctx, r, records, nil, false); recErr != nil {
			return recErr
		}
		if err != nil {
			rn.Logger.Warn("landing comment failed", "goal", r.Task.GoalID)
		}
	}
	return nil
}

func (rn *Runner) advanceLocal(ctx context.Context) {
	remote, ok, err := rn.Git.Upstream(ctx, rn.Branch)
	if err != nil || !ok {
		rn.Logger.Warn("main upstream unavailable")
		return
	}
	target := remote + "/" + rn.Branch
	head, _, err := rn.Git.MergeBase(ctx, target, target)
	if err != nil {
		rn.Logger.Warn("main tracking head unavailable")
		return
	}
	local, exists, err := rn.Git.BranchHead(ctx, rn.Branch)
	if err != nil {
		rn.Logger.Warn("local main unavailable")
		return
	}
	if local == head {
		return
	}
	if exists {
		forward, err := rn.Git.IsAncestor(ctx, local, head)
		if err != nil || !forward {
			rn.Logger.Warn("local main is not behind tracking head")
			return
		}
	}
	_, err = rn.Git.AdvanceBranch(ctx, rn.Branch, head, local)
	if err != nil {
		rn.Logger.Warn("local main not advanced", "reason", err.Error())
		return
	}
	if rn.Wake != nil {
		rn.Wake()
	}
}

func (rn *Runner) records(ctx context.Context, r *Run, records []gitops.CommandResult, cause error, git bool) error {
	for _, record := range records {
		call, _ := json.Marshal(map[string]any{"argv": record.Argv})
		result := map[string]any{"argv": record.Argv, "exit_code": record.ExitCode}
		if !git {
			result["stdout"], result["stderr"] = record.Stdout, record.Stderr
		}
		data, _ := json.Marshal(result)
		for _, event := range []struct {
			kind string
			data []byte
		}{{"tool_call", call}, {"tool_result", data}} {
			if err := rn.Store.AppendEvent(context.WithoutCancel(ctx), r.RunID, event.kind, string(event.data), rn.Clock.Now()); err != nil {
				return err
			}
		}
	}
	if cause != nil {
		return &agent.RunError{Failure: "release_failed", Cause: cause}
	}
	return nil
}
func gitFailure(err error) error {
	if err == nil {
		return nil
	}
	return &agent.RunError{Failure: "release_failed", Cause: err}
}
func commandExit(err error) int {
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	return -1
}
func body(text string) (string, func(), error) {
	file, err := os.CreateTemp("", "theora-land-*.md")
	if err != nil {
		return "", nil, err
	}
	remove := func() { _ = os.Remove(file.Name()) }
	_, err = file.WriteString(text)
	err = errors.Join(err, file.Close())
	if err != nil {
		remove()
		return "", nil, err
	}
	return file.Name(), remove, nil
}
