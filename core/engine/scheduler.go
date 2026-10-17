package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Tick is the sole engine entry point that changes task lifecycle state.
// Stage execution runs concurrently; completed outcomes are applied next tick.
func (e *Engine) Tick(ctx context.Context) (err error) {
	defer e.tickDone()
	e.reloadMain(ctx)
	e.reloadSettings(ctx)
	e.mu.Lock()
	defer e.mu.Unlock()
	defer func() {
		if err == nil && !e.stopping {
			err = e.planRetroWake(ctx)
		}
	}()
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
	if err := e.stopTasks(ctx); err != nil {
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
		// Design turns are user-facing; the switch waits for them via readWorkersActive.
		return e.startDesigner(ctx)
	}
	if err := e.admit(ctx); err != nil {
		return err
	}
	return e.startApprovedRun(ctx)
}

// Reload requests one upstream fetch before the next tick's normal checks.
// The caller sends Wake after recording the request.
func (e *Engine) Reload() {
	e.mu.Lock()
	e.reload = true
	e.mu.Unlock()
}

func (e *Engine) reloadMain(parent context.Context) {
	e.mu.Lock()
	requested := e.reload
	e.reload = false
	e.mu.Unlock()
	if !requested {
		return
	}
	ctx, cancel := e.deps.Clock.WithTimeout(parent, 30*time.Second)
	defer cancel()
	remote, err := e.mainRemote(ctx)
	if err == nil {
		err = e.refreshMain(ctx, remote)
	}
	if err != nil {
		e.deps.Logger.Warn("engine reload fetch failed", "stage", "main", "error", err)
	}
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
	return e.startCandidates(ctx, ready, graph.Startable(candidates, occupied, limits.SharedPaths), slots)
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
		waiting[goal.ID] = store.DesignHash(goal.Design) != goal.DesignPublished
	}
	var ready []graph.TaskRef
	for _, r := range e.executionReady(tasks, edges) {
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
	selected, err := e.executionSelected(ctx, r)
	if err != nil || !selected {
		return err
	}
	return e.startAdmitted(ctx, r)
}

func (e *Engine) startAdmitted(ctx context.Context, r graph.TaskRef) error {
	task, err := e.deps.Store.Task(ctx, r)
	if err != nil {
		return err
	}
	if e.active[taskKey{r.GoalID, r.ID}] != nil {
		return nil
	}
	if e.ctl.execution && task.Status == graph.Paused {
		return e.startPaused(ctx, task)
	}
	key := taskKey{r.GoalID, r.ID}
	if a := e.continued[key]; a != nil && task.Status == graph.Running {
		delete(e.continued, key)
		a.task = task
		e.launch(ctx, task, a)
		return nil
	}
	// A Maestro action (or human command) may have changed a ready snapshot.
	if task.Status != graph.ReadyStatus {
		return nil
	}
	return e.startReady(ctx, task)
}

func (e *Engine) startReady(ctx context.Context, task graph.Task) error {
	r := ref(task)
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
		if e.beforeAttempt != nil {
			e.beforeAttempt()
		}
		j.done <- e.runAttempt(workCtx, a, prior == nil)
		e.Wake()
	}()
}

func (e *Engine) collectCompleted(ctx context.Context) error {
	if err := e.collect(ctx); err != nil {
		return err
	}
	for _, slot := range []**backgroundJob{&e.brief, &e.cardSync, &e.retro, &e.maestro, &e.approved, &e.goalReview, &e.curator} {
		if err := collectBackground(slot); err != nil {
			return err
		}
	}
	return e.collectDesigners()
}

func (e *Engine) collect(ctx context.Context) error {
	for key, j := range e.active {
		select {
		case result := <-j.done:
			if err := e.stoppedResult(ctx, j, &result); err != nil {
				j.done <- result // Retain ownership until publication/cleanup is confirmed.
				return err
			}
			if result.err != nil && result.event.Kind != graph.AttemptMerged && result.event.Kind != graph.ReviewPassed {
				if j.userStop {
					j.done <- result
				} else {
					delete(e.active, key)
				}
				return result.err
			}
			delete(e.active, key)
			if e.stopping && result.event.Failure == graph.Interrupted && !j.userStop {
				continue // Keep running state for startup continuation or reset.
			}
			if err := e.applyCompleted(ctx, j.task, result); err != nil {
				return err
			}
		default:
		}
	}
	return nil
}

func (e *Engine) applyCompleted(ctx context.Context, task graph.Task, result outcome) error {
	if err := e.transition(ctx, task, result.event); err != nil {
		return err
	}
	e.mergedIssue(ctx, task, result.event)
	if result.event.Kind == graph.AttemptMerged || result.event.Kind == graph.ReviewPassed {
		path, branch := e.taskTree(task, task.Attempt)
		if err := e.finish(ctx, &attemptState{task: task, worktree: path, branch: branch}); err != nil {
			return err
		}
	}
	return result.err
}

// Run selects startup entries once, then ticks only on wake until cancelled. It waits at most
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
	reads := []*backgroundJob{e.maestro, e.approved, e.brief, e.curator, e.goalReview, e.retro, e.cardSync}
	for _, j := range e.designers {
		reads = append(reads, j)
	}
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
	if err := waitBackground(ctx, reads...); err != nil {
		return err
	}
	// A final tick records completed merges without admitting any new work.
	return e.Tick(ctx)
}
