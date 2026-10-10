package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

const HeadBranch = "theora-release"

type Run struct {
	Task                      graph.Task
	Round                     int
	RunID                     int64
	Worktree, Base, Candidate string
	Result                    *Result
	Usage                     store.Usage
	Align                     bool
}

type Result struct {
	PR               int             `json:"pr"`
	URL              string          `json:"url"`
	Head             string          `json:"head"`
	Gate             string          `json:"gate,omitempty"`
	Verdict          *string         `json:"verdict"`
	Findings         []agent.Finding `json:"findings,omitempty"`
	MergedCommit     string          `json:"merged_commit,omitempty"`
	FixGoal          string          `json:"fix_goal,omitempty"`
	HeadMoved        bool            `json:"head_moved,omitempty"`
	FixLimit         bool            `json:"fix_limit,omitempty"`
	NothingToRelease bool            `json:"nothing_to_release,omitempty"`
}

func (rn *Runner) Release(ctx context.Context, t Target, started func(runID int64)) error {
	task, head := t.Task, t.Head
	count, err := rn.Store.CountReleaseRuns(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID})
	if err != nil {
		return err
	}
	r := &Run{Task: task, Round: count + 1, Candidate: head, Worktree: rn.Path(), Align: t.Align}
	r.RunID, err = rn.Store.StartRun(ctx, store.Run{GoalID: task.GoalID, TaskID: task.ID, Attempt: task.Attempt, Round: r.Round, Stage: "release", CandidateCommit: head, Worktree: r.Worktree, StartedAt: rn.Clock.Now()})
	if err != nil {
		return err
	}
	started(r.RunID)
	out := &Result{Head: head}
	r.Result = out
	err = rn.steps(ctx, r, out)
	if ctx.Err() != nil {
		err = &agent.RunError{Failure: string(graph.Interrupted), Cause: ctx.Err()}
	}
	writeCtx, cancel := rn.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	// Stage failures are stored, not returned as engine failures. Storage and
	// ownership cleanup errors remain fatal, as for Maestro.
	return errors.Join(rn.Host.Finish(writeCtx, r, err), rn.Host.RemoveTree(writeCtx, r.Worktree))
}

func (rn *Runner) steps(ctx context.Context, r *Run, out *Result) error {
	remote, ok, err := rn.Git.Upstream(ctx, rn.Branch)
	if err != nil || !ok {
		return &agent.RunError{Failure: "release_failed"}
	}
	if r.Align {
		rn.alignAtStart(ctx, r)
	}
	if err := rn.publish(ctx, r, remote); err != nil {
		return err
	}
	released, err := rn.base(ctx, r, remote)
	if err != nil {
		return err
	}
	if released {
		out.NothingToRelease = true
		return nil
	}
	if err := rn.pushCommit(ctx, r, remote); err != nil {
		return err
	}
	report, output, err := rn.gate(ctx, r)
	if err != nil {
		return err
	}
	out.Gate = "fail"
	if report.Passed {
		out.Gate = "pass"
	}
	in, title, err := rn.input(ctx, r, remote)
	if err != nil {
		return err
	}
	in.Gate, in.GateOutput = report, output
	draft, err := rn.pr(ctx, r, &in, title)
	out.PR, out.URL = in.PR, in.URL
	if err != nil {
		return err
	}
	review, err := rn.review(ctx, r, &in)
	if err != nil {
		return err
	}
	if in.Gate.Passed {
		out.Verdict, out.Findings = &review.Verdict, review.Findings
	}
	return rn.finish(ctx, r, out, in, review, draft)
}

func (rn *Runner) base(ctx context.Context, r *Run, remote string) (bool, error) {
	target := remote + "/" + rn.ReleaseBranch
	remoteCommit, _, err := rn.Git.MergeBase(ctx, target, target)
	if err != nil {
		return false, err
	}
	released, err := rn.Git.IsAncestor(ctx, r.Candidate, remoteCommit)
	if err != nil {
		return false, err
	}
	r.Base, _, err = rn.Git.MergeBase(ctx, target, r.Candidate)
	if err != nil {
		return false, err
	}
	return released, rn.Store.SetReleaseBase(ctx, r.RunID, r.Base)
}

func (rn *Runner) gate(ctx context.Context, r *Run) (gate.Report, string, error) {
	if err := rn.noteStep(ctx, r.RunID, "gate"); err != nil {
		return gate.Report{}, "", err
	}
	if err := rn.Host.RemoveTree(ctx, r.Worktree); err != nil {
		return gate.Report{}, "", err
	}
	if err := rn.Git.AddWorktree(ctx, r.Worktree, "", r.Candidate); err != nil {
		return gate.Report{}, "", err
	}
	return rn.Host.Gate(ctx, r)
}

func (rn *Runner) review(ctx context.Context, r *Run, in *Input) (agent.Review, error) {
	if !in.Gate.Passed {
		return agent.Review{Verdict: "changes_requested"}, nil
	}
	if err := rn.prior(ctx, r.RunID, in); err != nil {
		return agent.Review{}, err
	}
	if err := rn.noteStep(ctx, r.RunID, "review"); err != nil {
		return agent.Review{}, err
	}
	review, usage, err := rn.Host.Review(ctx, r, Packet(*in))
	r.Usage = usage
	if err != nil {
		return agent.Review{}, err
	}
	return review, nil
}

func (rn *Runner) noteStep(ctx context.Context, runID int64, step string) error {
	return rn.Store.AppendEvent(ctx, runID, "note", `{"release_step":"`+step+`"}`, rn.Clock.Now())
}

func (rn *Runner) publish(ctx context.Context, r *Run, remote string) error {
	if err := rn.noteStep(ctx, r.RunID, "push"); err != nil {
		return err
	}
	err := rn.Git.Push(ctx, remote, rn.Branch)
	code := 0
	if err != nil {
		code = -1
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
	}
	record := gitops.CommandResult{Argv: []string{"git", "push", "--", remote, rn.Branch}, ExitCode: code}
	rn.Host.PushState(err != nil)
	if err := rn.records(ctx, r, []gitops.CommandResult{record}, err, true); err != nil {
		return err
	}
	fetched, err := rn.Git.Fetch(ctx, remote, rn.ReleaseBranch)
	return rn.records(ctx, r, []gitops.CommandResult{fetched}, err, true)
}

func (rn *Runner) pushCommit(ctx context.Context, r *Run, remote string) error {
	err := rn.Git.PushCommit(ctx, remote, r.Candidate, HeadBranch)
	code := 0
	if err != nil {
		code = -1
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
	}
	record := gitops.CommandResult{Argv: []string{"git", "push", "--", remote, r.Candidate + ":refs/heads/" + HeadBranch}, ExitCode: code}
	return rn.records(ctx, r, []gitops.CommandResult{record}, err, true)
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
		return &agent.RunError{Failure: "release_failed"}
	}
	return nil
}

func body(text string) (string, func(), error) {
	file, err := os.CreateTemp("", "theora-release-*.md")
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

func (rn *Runner) pr(ctx context.Context, r *Run, in *Input, title string) (bool, error) {
	if err := rn.noteStep(ctx, r.RunID, "pr"); err != nil {
		return false, err
	}
	n, url, draft, found, records, err := rn.Hosting.OpenPR(ctx, rn.ReleaseBranch, HeadBranch)
	if err := rn.records(ctx, r, records, err, false); err != nil {
		return false, err
	}
	if !found {
		path, remove, err := body(PRBody(*in))
		if err != nil {
			return false, err
		}
		defer remove()
		n, url, records, err = rn.Hosting.CreatePR(ctx, rn.ReleaseBranch, HeadBranch, title, path)
		if err := rn.records(ctx, r, records, err, false); err != nil {
			return false, err
		}
	}
	in.PR, in.URL = n, url
	return draft, nil
}

func (rn *Runner) finish(ctx context.Context, r *Run, out *Result, in Input, review agent.Review, draft bool) error {
	if err := rn.noteStep(ctx, r.RunID, "comment"); err != nil {
		return err
	}
	fix := !in.Gate.Passed || review.Verdict == "changes_requested"
	ids, err := rn.Store.GoalIDsWithPrefix(ctx, fmt.Sprintf("fix-%d-", in.PR))
	if err != nil {
		return err
	}
	limit := fix && len(ids) >= 3
	path, remove, err := body(Comment(in, review, limit))
	if err != nil {
		return err
	}
	defer remove()
	records, err := rn.Hosting.CommentPR(ctx, in.PR, path)
	if err := rn.records(ctx, r, records, err, false); err != nil {
		return err
	}
	if limit {
		out.FixLimit = true
		return nil
	}
	if fix {
		data, err := FixGoal(in, review.Findings, ids)
		if err != nil {
			return err
		}
		goal, tasks, edges, err := graph.ParseGoalSpec(data)
		if err != nil {
			return err
		}
		if err := rn.Store.AddGoal(ctx, goal, tasks, edges); err != nil {
			return err
		}
		out.FixGoal = goal.ID
		return nil
	}
	return rn.merge(ctx, r, out, in.PR, draft)
}

func (rn *Runner) merge(ctx context.Context, r *Run, out *Result, pr int, draft bool) error {
	if err := rn.noteStep(ctx, r.RunID, "merge"); err != nil {
		return err
	}
	head, records, err := rn.Hosting.PRHead(ctx, pr)
	if err := rn.records(ctx, r, records, err, false); err != nil {
		return err
	}
	if head != r.Candidate {
		out.HeadMoved = true
		return nil
	}
	if draft {
		records, err := rn.Hosting.ReadyPR(ctx, pr)
		if err := rn.records(ctx, r, records, err, false); err != nil {
			return err
		}
	}
	commit, records, err := rn.Hosting.MergePR(ctx, pr, r.Candidate)
	if err := rn.records(ctx, r, records, err, false); err != nil {
		return err
	}
	out.MergedCommit = commit
	rn.alignRelease(ctx, r)
	return nil
}

func (rn *Runner) alignAtStart(ctx context.Context, r *Run) {
	remote, ok, err := rn.Git.Upstream(ctx, rn.ReleaseBranch)
	if err != nil {
		rn.warnAdvance(err, -1)
		return
	}
	if !ok {
		return
	}
	rn.alignFrom(ctx, r, remote)
}

func (rn *Runner) alignRelease(ctx context.Context, r *Run) {
	remote, ok, err := rn.Git.Upstream(ctx, rn.Branch)
	if err != nil || !ok {
		if err == nil {
			err = errors.New("no upstream")
		}
		rn.warnAdvance(err, -1)
		return
	}
	rn.alignFrom(ctx, r, remote)
}

func (rn *Runner) alignFrom(ctx context.Context, r *Run, remote string) {
	fetched, err := rn.Git.Fetch(ctx, remote, rn.ReleaseBranch)
	if recErr := rn.noteGit(ctx, r, fetched); recErr != nil {
		rn.warnAdvance(recErr, -1)
		return
	}
	if err != nil {
		rn.warnAdvance(err, exitOf(fetched, err))
		return
	}
	rn.moveRelease(ctx, r, remote)
}

func (rn *Runner) moveRelease(ctx context.Context, r *Run, remote string) {
	target := remote + "/" + rn.ReleaseBranch
	remoteHead, _, err := rn.Git.MergeBase(ctx, target, target)
	if err != nil {
		rn.warnAdvance(err, -1)
		return
	}
	local, ok, err := rn.Git.BranchHead(ctx, rn.ReleaseBranch)
	if err != nil {
		rn.warnAdvance(err, -1)
		return
	}
	old := ""
	if ok {
		if local == remoteHead {
			return
		}
		forward, err := rn.Git.IsAncestor(ctx, local, remoteHead)
		if err != nil {
			rn.warnAdvance(err, -1)
			return
		}
		if !forward {
			rn.warnAdvance(errors.New("not a descendant"), 1)
			return
		}
		old = local
	}
	result, err := rn.Git.AdvanceBranch(ctx, rn.ReleaseBranch, remoteHead, old)
	if recErr := rn.noteGit(ctx, r, result); recErr != nil {
		rn.warnAdvance(recErr, -1)
	}
	if err != nil {
		rn.warnAdvance(err, exitOf(result, err))
		return
	}
	if rn.Wake != nil {
		rn.Wake()
	}
}

func (rn *Runner) noteGit(ctx context.Context, r *Run, result gitops.CommandResult) error {
	if len(result.Argv) == 0 {
		return nil
	}
	return rn.records(ctx, r, []gitops.CommandResult{result}, nil, true)
}

func (rn *Runner) warnAdvance(err error, code int) {
	rn.Logger.Warn("release branch not advanced", "reason", err.Error(), "exit_code", code)
}

func exitOf(result gitops.CommandResult, err error) int {
	if result.ExitCode != 0 {
		return result.ExitCode
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	return -1
}
