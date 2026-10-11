package engine

import (
	"context"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/release"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) releaser() *release.Runner {
	return &release.Runner{Store: e.deps.Store, Git: e.deps.Git, Hosting: e.deps.Hosting, Clock: e.deps.Clock, Logger: e.deps.Logger, Host: releaseHost{e}, ProjectPath: e.deps.ProjectPath, Branch: e.deps.Branch, Wake: e.Wake, SkipGate: !e.settings().Limits.LandGate}
}

func (e *Engine) resetRelease(ctx context.Context) error {
	return e.releaser().Reset(ctx)
}

func (e *Engine) checkRelease(ctx context.Context) error {
	if e.release == nil {
		if done, err := e.syncGoalDesigns(ctx); err != nil || !done {
			return err
		}
	}
	rn := e.releaser()
	t, ok, err := rn.Next(ctx, e.release != nil)
	if err != nil || !ok {
		return err
	}
	workCtx, cancel := context.WithCancel(ctx)
	j := &maestroJob{cancel: cancel, done: make(chan error, 1)}
	e.release = j
	go func() {
		defer cancel()
		j.done <- rn.Release(workCtx, t, func(id int64) {
			j.mu.Lock()
			j.runID = id
			j.mu.Unlock()
		})
		e.Wake()
	}()
	return nil
}

func (e *Engine) collectRelease() error {
	if e.release == nil {
		return nil
	}
	select {
	case err := <-e.release.done:
		e.release = nil
		return err
	default:
		return nil
	}
}

type releaseHost struct{ e *Engine }

func (h releaseHost) CanStart() bool { return h.e.canStart() }

func (h releaseHost) Sync(ctx context.Context, goal, head, main string) (string, error) {
	e := h.e
	e.mergeMu.Lock()
	defer e.mergeMu.Unlock()
	path, err := e.deps.Git.PrepareIntegration(ctx)
	if err != nil {
		return "", err
	}
	next, err := e.deps.Git.Merge(ctx, path, head, main)
	if err != nil {
		return "", err
	}
	if err := e.deps.Git.CasBranch(ctx, "goal/"+goal, next, head); err != nil {
		return "", err
	}
	return next, nil
}
func (h releaseHost) DeleteBranch(ctx context.Context, remote, goal, head string) error {
	repo, err := h.e.repo(ctx, h.e.deps.Branch)
	if err != nil {
		return err
	}
	return repo.DeleteGoalBranch(ctx, remote, goal, head)
}

func (h releaseHost) Gate(ctx context.Context, r *release.Run) (gate.Report, string, error) {
	e := h.e
	child := &attemptState{task: r.Task, round: r.Round, base: r.Base, candidate: r.Candidate, worktree: r.Worktree}
	err := e.stage(ctx, child, "gate", func() error { return e.gate(ctx, child, r.Worktree, r.Candidate, false, r.Base, r.Candidate) })
	if err != nil {
		writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if closeErr := e.closeStage(writeCtx, child, err, ""); closeErr != nil {
			return gate.Report{}, "", closeErr
		}
		if failure(err) != graph.GateFailed {
			return gate.Report{}, "", err
		}
		child.gateReport.Passed = false
	}
	return child.gateReport, child.gateOutput, nil
}

func (h releaseHost) Review(ctx context.Context, r *release.Run, packet string) (agent.Review, store.Usage, error) {
	a := &attemptState{task: r.Task, stage: "land", round: r.Round, base: r.Base, candidate: r.Candidate, worktree: r.Worktree, runID: r.RunID}
	spec := h.e.agentSpec(ctx, a, "reviewer")
	spec.Packet, spec.PriorFindings = packet, r.PriorFindings
	result, err := agent.Run(ctx, spec)
	usage := store.Usage{Input: result.Usage.Input, Output: result.Usage.Output, CachedInput: result.Usage.CachedInput}
	if err != nil {
		return agent.Review{}, usage, err
	}
	if result.Review == nil {
		return agent.Review{}, usage, &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	return *result.Review, usage, nil
}

func (h releaseHost) Finish(ctx context.Context, r *release.Run, cause error) error {
	e := h.e
	// Ready Tasks and their land result link become visible to admission together.
	e.mu.Lock()
	defer e.mu.Unlock()
	var task *graph.Task
	if cause == nil && r.Result.Needs != "" {
		task, cause = h.planTask(ctx, r, r.GateOutput)
	}
	a := &attemptState{task: r.Task, stage: "land", round: r.Round, base: r.Base, candidate: r.Candidate, worktree: r.Worktree, runID: r.RunID, result: r.Result, usage: r.Usage}
	if failure(cause) == graph.ProviderRejected {
		e.providerMu.Lock()
		e.pauseAuth(r.Task.GoalID+"/"+r.Task.ID, r.RunID, "land", cause)
		e.providerMu.Unlock()
	}
	if err := e.closeStage(ctx, a, cause, ""); err != nil {
		return err
	}
	// A ready Task is never published before its durable source result.
	if task != nil {
		return e.deps.Store.AddTask(ctx, task.GoalID, *task)
	}
	return nil
}

func (h releaseHost) RemoveTree(ctx context.Context, path string) error {
	return h.e.removeTaskTree(ctx, path, "")
}

func (h releaseHost) PushState(failed bool) { h.e.statePush(failed) }
