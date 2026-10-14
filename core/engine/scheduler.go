package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Tick is the sole engine entry point that changes task lifecycle state.
// Stage execution runs concurrently; completed outcomes are applied next tick.
func (e *Engine) Tick(ctx context.Context) error {
	defer e.tickDone()
	e.reloadSettings(ctx)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.touchWaits = map[string][]string{}
	defer func() { e.stateTouchWaits(e.touchWaits) }()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !e.reset {
		if err := e.resetTasks(ctx); err != nil {
			return err
		}
	}
	if err := e.stopDesigner(ctx); err != nil {
		return err
	}
	if err := e.collectCompleted(ctx); err != nil {
		return err
	}
	if e.stopping {
		return nil
	}
	if err := e.startCardSync(ctx); err != nil {
		return err
	}
	if err := e.readControl(ctx); err != nil {
		return err
	}
	e.advanceLocal(ctx)
	if _, err := e.syncGoalDesigns(ctx); err != nil {
		return err
	}
	if err := e.checkCurator(ctx); err != nil {
		return err
	}
	if err := e.checkRebuild(ctx); err != nil {
		return err
	}
	if e.switching != nil {
		return nil
	}
	return e.admit(ctx)
}

func (e *Engine) admit(ctx context.Context) error {
	ready, err := e.ready(ctx)
	if err != nil {
		return err
	}
	ready, err = e.checkGoalReviews(ctx, ready)
	if err != nil {
		return err
	}
	var candidates []graph.TaskRef
	var occupied []graph.Task
	limits := e.settings().Limits
	defer func() {
		e.touchWaits = touchWaitsAfterAdmit(candidates, occupied, func(r graph.TaskRef) bool {
			return e.active[taskKey{r.GoalID, r.ID}] != nil
		}, limits.SharedPaths)
	}()
	if !e.canStart() {
		// No selection occurs, but actual occupied tasks can still block ready work.
		running, err := e.deps.Store.RunningTasks(ctx)
		if err != nil {
			return err
		}
		candidates, occupied = e.controlCandidates(ready, running)
		return nil
	}
	if err := e.startAncillary(ctx); err != nil {
		return err
	}
	running, err := e.deps.Store.RunningTasks(ctx)
	if err != nil {
		return err
	}
	candidates, occupied = e.controlCandidates(ready, running)
	limits = e.settings().Limits
	slots := limits.MaxParallelTasks - len(occupied)
	for _, r := range graph.Startable(candidates, occupied, limits.SharedPaths) {
		if slots <= 0 || !e.canStart() {
			break
		}
		key := taskKey{r.GoalID, r.ID}
		if a := e.continued[key]; a != nil {
			delete(e.continued, key)
			e.launch(ctx, a.task, a)
		} else if err := e.start(ctx, r); err != nil {
			return err
		}
		slots--
	}
	return nil
}

// startAncillary admits the non-Task roles before the Task occupancy snapshot.
func (e *Engine) startAncillary(ctx context.Context) error {
	if err := e.startBrief(ctx); err != nil {
		return err
	}
	if err := e.startDesigner(ctx); err != nil {
		return err
	}
	if !e.ctl.ancillary() {
		return nil
	}
	if err := e.startRetro(ctx); err != nil {
		return err
	}
	return e.startMaestro(ctx)
}

func touchWaitsAfterAdmit(candidates []graph.TaskRef, occupied []graph.Task, started func(graph.TaskRef) bool, shared []string) map[string][]string {
	active := make([]graph.TaskRef, 0, len(occupied)+len(candidates))
	for _, task := range occupied {
		active = append(active, ref(task))
	}
	var waiting []graph.TaskRef
	for _, r := range candidates {
		if started(r) {
			active = append(active, r)
		} else {
			waiting = append(waiting, r)
		}
	}
	return graph.TouchWaits(waiting, active, shared)
}

func (e *Engine) ready(ctx context.Context) ([]graph.TaskRef, error) {
	tasks, edges, err := e.graph(ctx)
	if err != nil {
		return nil, err
	}
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return nil, err
	}
	waiting := make(map[string]bool, len(goals))
	for _, goal := range goals {
		waiting[goal.ID] = (goal.Issue == 0 && !strings.HasPrefix(goal.ID, "theora-")) || store.DesignHash(goal.Design) != goal.DesignPublished
	}
	var ready []graph.TaskRef
	for _, r := range graph.Ready(tasks, edges) {
		if waiting[r.GoalID] {
			continue
		}
		ready = append(ready, r)
		task, err := e.deps.Store.Task(ctx, r)
		if err != nil {
			return nil, err
		}
		if task.Status == graph.Pending {
			if err := e.transition(ctx, task, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true}); err != nil {
				return nil, err
			}
		}
	}
	return ready, nil
}

func (e *Engine) graph(ctx context.Context) ([]graph.Task, []graph.Edge, error) {
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return nil, nil, err
	}
	var tasks []graph.Task
	var edges []graph.Edge
	for _, goal := range goals {
		part, err := e.deps.Store.Tasks(ctx, goal.ID)
		if err != nil {
			return nil, nil, err
		}
		links, err := e.deps.Store.Edges(ctx, goal.ID)
		if err != nil {
			return nil, nil, err
		}
		tasks = append(tasks, part...)
		for _, edge := range links {
			if edge.GoalID == goal.ID {
				edges = append(edges, edge)
			}
		}
	}
	return tasks, edges, nil
}

func (e *Engine) transition(ctx context.Context, task graph.Task, event graph.Event) error {
	tr, err := graph.Next(task, event)
	if err != nil {
		return err
	}
	return e.deps.Store.ApplyTransition(ctx, ref(task), tr, e.deps.Clock.Now())
}

func (e *Engine) start(ctx context.Context, r graph.TaskRef) error {
	task, err := e.deps.Store.Task(ctx, r)
	if err != nil {
		return err
	}
	// A Maestro action (or human command) may have changed a ready snapshot.
	if task.Status != graph.ReadyStatus {
		return nil
	}
	prior, err := e.pendingMerge(ctx, task)
	if err != nil {
		return err
	}
	if prior == nil {
		prior, err = e.grantedLinesEntry(ctx, task)
		if err != nil {
			return err
		}
	}
	if prior == nil {
		prior, err = e.answeredImplement(ctx, task)
		if err != nil {
			return err
		}
	}
	if prior == nil {
		prior, err = e.providerEntry(ctx, task)
		if err != nil {
			return err
		}
	}
	if err := e.transition(ctx, task, graph.Event{Kind: graph.AttemptStarted}); err != nil {
		return err
	}
	task, err = e.deps.Store.Task(ctx, r)
	if err != nil {
		return err
	}
	if prior != nil {
		prior.task = task
	}
	e.launch(ctx, task, prior)
	return nil
}

func (e *Engine) launch(ctx context.Context, task graph.Task, prior *attemptState) {
	workCtx, cancel := context.WithCancel(ctx)
	j := &job{task: task, cancel: cancel, done: make(chan outcome, 1)}
	e.active[taskKey{task.GoalID, task.ID}] = j
	a := e.newAttempt(task, prior)
	a.job = j
	go func() {
		defer cancel()
		j.done <- e.runAttempt(workCtx, a, prior == nil)
		e.Wake()
	}()
}

func (e *Engine) collectCompleted(ctx context.Context) error {
	if err := e.collect(ctx); err != nil {
		return err
	}
	if err := e.collectBrief(); err != nil {
		return err
	}
	if err := e.collectDesigner(); err != nil {
		return err
	}
	if e.cardSync != nil {
		select {
		case err := <-e.cardSync.done:
			e.cardSync = nil
			if err != nil {
				return err
			}
		default:
		}
	}
	if err := e.collectRetro(); err != nil {
		return err
	}
	if err := e.collectMaestro(); err != nil {
		return err
	}
	if err := e.collectGoalReview(); err != nil {
		return err
	}
	return e.collectCurator()
}

func (e *Engine) collect(ctx context.Context) error {
	for key, j := range e.active {
		select {
		case result := <-j.done:
			delete(e.active, key)
			if result.err != nil && result.event.Kind != graph.AttemptMerged {
				return result.err
			}
			if e.stopping && result.event.Failure == graph.Interrupted {
				continue // Keep running state for startup continuation or reset.
			}
			if err := e.transition(ctx, j.task, result.event); err != nil {
				return err
			}
			e.mergedIssue(ctx, j.task, result.event)
			if result.event.Kind == graph.AttemptMerged {
				path, branch := e.taskTree(j.task, j.task.Attempt)
				if err := e.finish(ctx, &attemptState{task: j.task, worktree: path, branch: branch}); err != nil {
					return err
				}
			}
			if result.err != nil {
				return result.err
			}
		default:
		}
	}
	return nil
}

// Run selects startup entries once and ticks until cancelled. It waits at most
// 30 seconds for model requests and child processes to stop. Startup can continue
// interrupted implement work using its existing runs, events and worktree.
func (e *Engine) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	e.providerMu.Lock()
	e.runCtx = ctx
	e.providerMu.Unlock()
	e.stateJudgeReset()
	if err := e.Reset(ctx); err != nil {
		return err
	}
	for {
		if err := e.Tick(ctx); err != nil {
			stopErr := e.stop(ctx)
			var restart *ErrRestartInto
			if errors.As(err, &restart) {
				if stopErr != nil {
					return stopErr
				}
				e.stateRestart("rebuild: " + e.switching.head)
			}
			return errors.Join(err, stopErr)
		}
		if err := e.waitTick(ctx); err != nil {
			return errors.Join(err, e.stop(ctx))
		}
	}
}

func (e *Engine) stop(parent context.Context) error {
	e.mu.Lock()
	e.stopping = true
	ctx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
	defer cancel()
	reads := []*maestroJob{e.maestro, e.brief, e.designer, e.curator, e.goalReview, e.retro, e.cardSync}
	for _, j := range reads {
		if j != nil {
			j.cancel()
		}
	}
	building := e.building
	if building != nil {
		building.cancel()
	}
	jobs := make([]*job, 0, len(e.active))
	for _, j := range e.active {
		j.cancel()
		jobs = append(jobs, j)
	}
	// Actions also take mu; release it before waiting so cancelled actions can
	// observe their context and finish without a shutdown lock cycle.
	e.mu.Unlock()
	if building != nil {
		select {
		case out := <-building.done:
			building.done <- out
		case <-ctx.Done():
			return fmt.Errorf("build shutdown exceeded 30s: %w", ctx.Err())
		}
	}
	for _, j := range jobs {
		select {
		case out := <-j.done:
			j.done <- out
		case <-ctx.Done():
			return fmt.Errorf("engine shutdown exceeded 30s: %w", ctx.Err())
		}
	}
	if err := waitReads(ctx, reads...); err != nil {
		return err
	}
	// A final tick records completed merges without admitting any new work.
	return e.Tick(ctx)
}

func waitReads(ctx context.Context, jobs ...*maestroJob) error {
	for _, j := range jobs {
		if j == nil {
			continue
		}
		select {
		case err := <-j.done:
			j.done <- err
		case <-ctx.Done():
			return fmt.Errorf("read job shutdown exceeded 30s: %w", ctx.Err())
		}
	}
	return nil
}
