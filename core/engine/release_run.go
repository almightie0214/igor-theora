package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/release"
	"github.com/almightie0214/igor-theora/core/store"
)

const releaseHeadBranch = "theora-release"

type releaseResult struct {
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

func (e *Engine) runRelease(ctx context.Context, task graph.Task, head string, j *maestroJob) error {
	count, err := e.deps.Store.CountReleaseRuns(ctx, ref(task))
	if err != nil {
		return err
	}
	a := &attemptState{task: task, stage: "release", round: count + 1, candidate: head, worktree: e.releasePath()}
	a.runID, err = e.deps.Store.StartRun(ctx, store.Run{GoalID: task.GoalID, TaskID: task.ID, Attempt: task.Attempt, Round: a.round, Stage: "release", CandidateCommit: head, Worktree: a.worktree, StartedAt: e.deps.Clock.Now()})
	if err != nil {
		return err
	}
	j.mu.Lock()
	j.runID = a.runID
	j.mu.Unlock()
	out := &releaseResult{Head: head}
	a.result = out
	err = e.releaseSteps(ctx, a, out)
	if ctx.Err() != nil {
		err = &agent.RunError{Failure: string(graph.Interrupted), Cause: ctx.Err()}
	}
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if failure(err) == graph.ProviderRejected {
		e.providerMu.Lock()
		e.pauseAuth(task.GoalID+"/"+task.ID, a.runID, "release", err)
		e.providerMu.Unlock()
	}
	// Stage failures are stored, not returned as engine failures. Storage and
	// ownership cleanup errors remain fatal, as for Maestro.
	return errors.Join(e.closeStage(writeCtx, a, err, ""), e.removeTaskTree(writeCtx, a.worktree, ""))
}

func (e *Engine) releaseSteps(ctx context.Context, a *attemptState, out *releaseResult) error {
	remote, ok, err := e.deps.Git.Upstream(ctx, e.deps.Branch)
	if err != nil || !ok {
		return &agent.RunError{Failure: "release_failed"}
	}
	if err := e.releasePublish(ctx, a, remote); err != nil {
		return err
	}
	released, err := e.releaseBase(ctx, a, remote)
	if err != nil {
		return err
	}
	if released {
		out.NothingToRelease = true
		return nil
	}
	if err := e.releasePushCommit(ctx, a, remote); err != nil {
		return err
	}
	child, err := e.releaseGate(ctx, a)
	if err != nil {
		return err
	}
	out.Gate = "fail"
	if child.gateReport.Passed {
		out.Gate = "pass"
	}
	in, title, err := e.releaseInput(ctx, a, remote)
	if err != nil {
		return err
	}
	in.Gate, in.GateOutput = child.gateReport, child.gateOutput
	draft, err := e.releasePR(ctx, a, &in, title)
	out.PR, out.URL = in.PR, in.URL
	if err != nil {
		return err
	}
	review, err := e.releaseReview(ctx, a, &in)
	if err != nil {
		return err
	}
	if in.Gate.Passed {
		out.Verdict, out.Findings = &review.Verdict, review.Findings
	}
	return e.releaseFinish(ctx, a, out, in, review, draft)
}

func (e *Engine) releaseBase(ctx context.Context, a *attemptState, remote string) (bool, error) {
	target := remote + "/" + e.deps.ReleaseBranch
	remoteCommit, _, err := e.deps.Git.MergeBase(ctx, target, target)
	if err != nil {
		return false, err
	}
	released, err := e.deps.Git.IsAncestor(ctx, a.candidate, remoteCommit)
	if err != nil {
		return false, err
	}
	a.base, _, err = e.deps.Git.MergeBase(ctx, target, a.candidate)
	if err != nil {
		return false, err
	}
	return released, e.deps.Store.SetReleaseBase(ctx, a.runID, a.base)
}

func (e *Engine) releaseGate(ctx context.Context, a *attemptState) (*attemptState, error) {
	if err := e.noteReleaseStep(ctx, a.runID, "gate"); err != nil {
		return nil, err
	}
	if err := e.removeTaskTree(ctx, a.worktree, ""); err != nil {
		return nil, err
	}
	if err := e.deps.Git.AddWorktree(ctx, a.worktree, "", a.candidate); err != nil {
		return nil, err
	}
	child := *a
	child.runID = 0
	err := e.stage(ctx, &child, "gate", func() error { return e.gate(ctx, &child, a.worktree, a.candidate, false) })
	if err != nil {
		writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if closeErr := e.closeStage(writeCtx, &child, err, ""); closeErr != nil {
			return nil, closeErr
		}
		if failure(err) != graph.GateFailed {
			return nil, err
		}
		child.gateReport.Passed = false
	}
	return &child, nil
}

func (e *Engine) releaseReview(ctx context.Context, a *attemptState, in *release.Input) (agent.Review, error) {
	if !in.Gate.Passed {
		return agent.Review{Verdict: "changes_requested"}, nil
	}
	if err := e.releasePrior(ctx, a.runID, in); err != nil {
		return agent.Review{}, err
	}
	if err := e.noteReleaseStep(ctx, a.runID, "review"); err != nil {
		return agent.Review{}, err
	}
	spec := e.agentSpec(ctx, a, "reviewer")
	spec.Packet = release.Packet(*in)
	result, err := agent.Run(ctx, spec)
	a.usage = store.Usage{Input: result.Usage.Input, Output: result.Usage.Output, CachedInput: result.Usage.CachedInput}
	if err != nil {
		return agent.Review{}, err
	}
	if result.Review == nil {
		return agent.Review{}, &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	return *result.Review, nil
}

func (e *Engine) noteReleaseStep(ctx context.Context, runID int64, step string) error {
	return e.deps.Store.AppendEvent(ctx, runID, "note", `{"release_step":"`+step+`"}`, e.deps.Clock.Now())
}

func (e *Engine) releasePublish(ctx context.Context, a *attemptState, remote string) error {
	if err := e.noteReleaseStep(ctx, a.runID, "push"); err != nil {
		return err
	}
	err := e.deps.Git.Push(ctx, remote, e.deps.Branch)
	code := 0
	if err != nil {
		code = -1
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
	}
	record := gitops.CommandResult{Argv: []string{"git", "push", "--", remote, e.deps.Branch}, ExitCode: code}
	e.statePush(err != nil)
	if err := e.releaseRecords(ctx, a, []gitops.CommandResult{record}, err, true); err != nil {
		return err
	}
	fetched, err := e.deps.Git.Fetch(ctx, remote, e.deps.ReleaseBranch)
	return e.releaseRecords(ctx, a, []gitops.CommandResult{fetched}, err, true)
}

func (e *Engine) releasePushCommit(ctx context.Context, a *attemptState, remote string) error {
	err := e.deps.Git.PushCommit(ctx, remote, a.candidate, releaseHeadBranch)
	code := 0
	if err != nil {
		code = -1
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
	}
	record := gitops.CommandResult{Argv: []string{"git", "push", "--", remote, a.candidate + ":refs/heads/" + releaseHeadBranch}, ExitCode: code}
	return e.releaseRecords(ctx, a, []gitops.CommandResult{record}, err, true)
}

func (e *Engine) releaseRecords(ctx context.Context, a *attemptState, records []gitops.CommandResult, cause error, git bool) error {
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
			if err := e.deps.Store.AppendEvent(context.WithoutCancel(ctx), a.runID, event.kind, string(event.data), e.deps.Clock.Now()); err != nil {
				return err
			}
		}
	}
	if cause != nil {
		return &agent.RunError{Failure: "release_failed"}
	}
	return nil
}

func releaseBody(text string) (string, func(), error) {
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

func (e *Engine) releasePR(ctx context.Context, a *attemptState, in *release.Input, title string) (bool, error) {
	if err := e.noteReleaseStep(ctx, a.runID, "pr"); err != nil {
		return false, err
	}
	n, url, draft, found, records, err := e.deps.Hosting.OpenPR(ctx, e.deps.ReleaseBranch, releaseHeadBranch)
	if err := e.releaseRecords(ctx, a, records, err, false); err != nil {
		return false, err
	}
	if !found {
		path, remove, err := releaseBody(release.PRBody(*in))
		if err != nil {
			return false, err
		}
		defer remove()
		n, url, records, err = e.deps.Hosting.CreatePR(ctx, e.deps.ReleaseBranch, releaseHeadBranch, title, path)
		if err := e.releaseRecords(ctx, a, records, err, false); err != nil {
			return false, err
		}
	}
	in.PR, in.URL = n, url
	return draft, nil
}

func (e *Engine) releaseFinish(ctx context.Context, a *attemptState, out *releaseResult, in release.Input, review agent.Review, draft bool) error {
	if err := e.noteReleaseStep(ctx, a.runID, "comment"); err != nil {
		return err
	}
	fix := !in.Gate.Passed || review.Verdict == "changes_requested"
	ids, err := e.deps.Store.GoalIDsWithPrefix(ctx, fmt.Sprintf("fix-%d-", in.PR))
	if err != nil {
		return err
	}
	limit := fix && len(ids) >= 3
	path, remove, err := releaseBody(release.Comment(in, review, limit))
	if err != nil {
		return err
	}
	defer remove()
	records, err := e.deps.Hosting.CommentPR(ctx, in.PR, path)
	if err := e.releaseRecords(ctx, a, records, err, false); err != nil {
		return err
	}
	if limit {
		out.FixLimit = true
		return nil
	}
	if fix {
		data, err := release.FixGoal(in, review.Findings, ids)
		if err != nil {
			return err
		}
		goal, tasks, edges, err := graph.ParseGoalSpec(data)
		if err != nil {
			return err
		}
		if err := e.deps.Store.AddGoal(ctx, goal, tasks, edges); err != nil {
			return err
		}
		out.FixGoal = goal.ID
		return nil
	}
	return e.releaseMerge(ctx, a, out, in.PR, draft)
}

func (e *Engine) releaseMerge(ctx context.Context, a *attemptState, out *releaseResult, pr int, draft bool) error {
	if err := e.noteReleaseStep(ctx, a.runID, "merge"); err != nil {
		return err
	}
	head, records, err := e.deps.Hosting.PRHead(ctx, pr)
	if err := e.releaseRecords(ctx, a, records, err, false); err != nil {
		return err
	}
	if head != a.candidate {
		out.HeadMoved = true
		return nil
	}
	if draft {
		records, err := e.deps.Hosting.ReadyPR(ctx, pr)
		if err := e.releaseRecords(ctx, a, records, err, false); err != nil {
			return err
		}
	}
	commit, records, err := e.deps.Hosting.MergePR(ctx, pr, a.candidate)
	if err := e.releaseRecords(ctx, a, records, err, false); err != nil {
		return err
	}
	out.MergedCommit = commit
	return nil
}
