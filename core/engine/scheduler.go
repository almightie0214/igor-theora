package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// The only entry that changes task lifecycle state; stage work runs concurrently and outcomes apply on the next tick.
func (e *Engine) Tick(ctx context.Context) (err error) {
	defer e.tickDone()
	e.reloadSettings(ctx)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.stopping {
		return nil
	}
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
	return e.schedule(ctx)
}

// Called under mu after startup, stop requests and completed work have been collected.
func (e *Engine) schedule(ctx context.Context) error {
	if err := e.startCardSync(ctx); err != nil {
		return err
	}
	if err := e.readControl(ctx); err != nil {
		return err
	}
	if err := e.syncTaskCaches(ctx); err != nil {
		return err
	}
	e.advanceLocal(ctx)
	if _, err := e.syncGoalDesigns(ctx); err != nil {
		return err
	}
	if err := e.checkRebuild(ctx); err != nil {
		return err
	}
	if err := e.checkCurator(ctx); err != nil {
		return err
	}
	if e.switching != nil || (e.deps.Switch != nil && e.deps.Switch.Pending()) {
		// Design turns are user-facing; the switch waits for them via readWorkersActive.
		return e.startDesigner(ctx)
	}
	if err := e.admit(ctx); err != nil {
		return err
	}
	return e.startApprovedRun(ctx)
}

func (e *Engine) admit(ctx context.Context) error {
	ready, err := e.dependencyReady(ctx)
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
	limit := limits.MaxParallelTasks
	if e.deps.Slots != nil {
		limit = e.deps.Slots.Available()
	}
	plan, err := e.ready(ctx, ready, candidates, occupied, limit, limits.SharedPaths)
	if err != nil {
		return err
	}
	return e.startCandidates(ctx, ready, plan.Start, plan.Slots)
}

// Admits the non-Task roles before the Task occupancy snapshot.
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
	for _, start := range []func(context.Context) error{e.startRetro, e.startCheck, e.startWiki, e.startMaestro} {
		if err := start(ctx); err != nil {
			return err
		}
	}
	return nil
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

// Replan without rejected Goals before reserving touches or yielding occupied slots.
func (e *Engine) ready(ctx context.Context, ready, candidates []graph.TaskRef, occupied []graph.Task, limit int, shared []string) (graph.AdmissionPlan, error) {
	checked := map[string]bool{}
	for {
		e.stageMu.Lock()
		plan := e.admissionPlan(candidates, occupied, limit, shared)
		selected, id := designSelection(ready, plan.Start, plan.Slots, checked)
		if id == "" {
			plan.Start = selected
			plan, err := e.holdAdmission(ctx, plan)
			e.stageMu.Unlock()
			return plan, err
		}
		e.stageMu.Unlock()
		goal, err := e.deps.Store.Goal(ctx, id)
		if err != nil {
			return graph.AdmissionPlan{}, err
		}
		valid, err := e.designOnMain(ctx, goal)
		if err != nil {
			return graph.AdmissionPlan{}, err
		}
		checked[id] = true
		if !valid {
			var eligible []graph.TaskRef
			for _, candidate := range candidates {
				if candidate.GoalID != id {
					eligible = append(eligible, candidate)
				}
			}
			candidates = eligible
		}
	}
}

func designSelection(ready, candidates []graph.TaskRef, slots int, checked map[string]bool) ([]graph.TaskRef, string) {
	var selected []graph.TaskRef
	for _, group := range compareGroups(ready, candidates) {
		if len(group) > slots {
			continue
		}
		if id := group[0].GoalID; !checked[id] {
			return nil, id
		}
		selected = append(selected, group...)
		slots -= len(group)
	}
	return selected, ""
}

func (e *Engine) dependencyReady(ctx context.Context) ([]graph.TaskRef, error) {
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
	task, allowed, err := e.startEligible(ctx, r, true)
	if err != nil || !allowed {
		return err
	}
	return e.startTask(ctx, task)
}

func (e *Engine) startAdmitted(ctx context.Context, r graph.TaskRef) error {
	task, allowed, err := e.startEligible(ctx, r, false)
	if err != nil || !allowed {
		return err
	}
	return e.startTask(ctx, task)
}

// A comparison group has already accepted selection as a unit; ordinary starts and priority holds must recheck it.
func (e *Engine) startEligible(ctx context.Context, r graph.TaskRef, selection bool) (graph.Task, bool, error) {
	if selection {
		selected, err := e.executionSelected(ctx, r)
		if err != nil || !selected {
			return graph.Task{}, false, err
		}
	}
	task, err := e.deps.Store.Task(ctx, r)
	if err != nil {
		return task, false, err
	}
	key := taskKey{r.GoalID, r.ID}
	allowed := task.Status == graph.ReadyStatus || (e.ctl.execution && task.Status == graph.Paused) ||
		(task.Status == graph.Running && e.continued[key] != nil)
	return task, allowed && e.active[key] == nil, nil
}

func (e *Engine) startTask(ctx context.Context, task graph.Task) error {
	if task.Status == graph.Paused {
		return e.startPaused(ctx, task)
	}
	key := taskKey{task.GoalID, task.ID}
	if task.Status == graph.Running {
		a := e.continued[key]
		delete(e.continued, key)
		a.task = task
		e.launch(ctx, task, a)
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
	j := &job{task: task, started: e.deps.Clock.Now(), cancel: cancel, done: make(chan outcome, 1)}
	e.active[taskKey{task.GoalID, task.ID}] = j
	a := e.newAttempt(task, prior)
	a.job = j
	go func() {
		defer cancel()
		if e.beforeAttempt != nil {
			e.beforeAttempt()
		}
		result := e.runAttempt(workCtx, a, prior == nil)
		if e.deps.Slots != nil {
			e.deps.Slots.Give(1)
		}
		j.done <- result
		e.Wake()
	}()
}

func (e *Engine) collectCompleted(ctx context.Context) error {
	if err := e.collect(ctx); err != nil {
		return err
	}
	for _, slot := range []**backgroundJob{&e.brief, &e.cardSync, &e.retro, &e.check, &e.wiki, &e.maestro, &e.approved, &e.goalReview, &e.curator} {
		if err := collectBackground(slot); err != nil {
			return err
		}
	}
	return e.collectDesigners(ctx)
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
				return workerError(result.err)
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
	if result.event.Kind == graph.AttemptMerged || result.event.Kind == graph.ReviewPassed {
		stage := "merge"
		if result.event.Kind == graph.ReviewPassed {
			stage = "review"
		}
		run, err := e.deps.Store.LastRun(ctx, ref(task), stage)
		if err != nil {
			return err
		}
		if err := e.requestCheck(ctx, task, run.ID, result.event.Commit); err != nil {
			return err
		}
	}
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
	return workerError(result.err)
}

// Selects startup entries once, then ticks only on wake; waits at most 30 seconds for model requests and child processes to stop.
// Startup can continue interrupted implement work from its existing runs, events and worktree.
func (e *Engine) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	e.runMu.Lock()
	if e.leaving {
		e.runMu.Unlock()
		return nil
	}
	e.runCancel, e.runDone = cancel, make(chan struct{})
	defer close(e.runDone)
	e.runMu.Unlock()
	e.mu.Lock()
	stopping := e.stopping
	e.mu.Unlock()
	if stopping {
		return nil
	}
	e.providerMu.Lock()
	e.runCtx = ctx
	e.providerMu.Unlock()
	e.stateJudgeReset()
	if err := e.Reset(ctx); err != nil {
		return err
	}
	for {
		if err := e.Tick(ctx); err != nil {
			return e.endRun(ctx, err)
		}
		if err := e.waitTick(ctx); err != nil {
			return e.endRun(ctx, err)
		}
	}
}

func (e *Engine) endRun(ctx context.Context, err error) error {
	cause := runFailure(ctx, err)
	if cause != nil {
		err = cause
	} else if ctx.Err() != nil {
		err = ctx.Err()
	}
	var restart *ErrRestartInto
	if stopErr := e.stop(ctx); stopErr != nil {
		// A cancellation marker must not let the host discard a real final-collection failure.
		if cause == nil || errors.As(err, &restart) {
			return stopErr
		}
		return runFailure(context.WithoutCancel(ctx), errors.Join(err, stopErr))
	}
	if errors.As(err, &restart) {
		e.stateRestart("rebuild: " + e.switching.head)
	}
	return err
}

type runFault struct {
	error
	causes []error
}

func (e *runFault) Unwrap() []error { return e.causes }

func runFailure(ctx context.Context, err error) error {
	if fault, ok := err.(*workerFault); ok {
		return runFailure(context.WithoutCancel(ctx), fault.error)
	}
	var causes []error
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		causes = joined.Unwrap()
	} else if cause := errors.Unwrap(err); cause != nil {
		causes = []error{cause}
	} else {
		// database/sql can report its automatic rollback; SQLite reports SQLITE_INTERRUPT (9).
		code, ok := err.(interface{ Code() int })
		if err == context.Canceled || ctx.Err() != nil && (err == sql.ErrTxDone || ok && code.Code() == 9) {
			return nil
		}
		return err
	}
	var failures []error
	for _, cause := range causes {
		if failure := runFailure(ctx, cause); failure != nil {
			failures = append(failures, failure)
		}
	}
	if len(failures) == 0 {
		return nil
	}
	if !errors.Is(err, context.Canceled) {
		return err
	}
	return &runFault{err, failures}
}

// Leave keeps the Store owned until Run and all workers have stopped.
func (e *Engine) Leave(ctx context.Context) error {
	e.runMu.Lock()
	e.leaving = true
	cancel, done := e.runCancel, e.runDone
	if cancel != nil {
		cancel()
	}
	e.runMu.Unlock()
	e.mu.Lock()
	e.stopping = true
	e.mu.Unlock()
	if done != nil {
		<-done
	}
	return e.stop(ctx)
}

func (e *Engine) stop(parent context.Context) error {
	e.stopMu.Lock()
	defer e.stopMu.Unlock()
	if e.stopped {
		return e.stopResult
	}
	e.runMu.Lock()
	leaving := e.leaving
	e.runMu.Unlock()
	e.mu.Lock()
	e.stopping = true
	ctx := context.WithoutCancel(parent)
	cancel := func() {}
	if !leaving {
		ctx, cancel = e.deps.Clock.WithTimeout(ctx, 30*time.Second)
	}
	defer cancel()
	e.stopResult = e.stopWorkers(ctx)
	if failure := runFailure(ctx, e.stopResult); failure != nil || ctx.Err() == nil {
		e.stopResult = failure
	}
	return e.stopResult
}

// Called with mu held; releases it before joining because Actions also take mu.
func (e *Engine) stopWorkers(ctx context.Context) error {
	joinCaches := e.cancelChatCaches()
	joinTaskCaches := e.cancelTaskCaches()
	reads := []*backgroundJob{e.maestro, e.approved, e.brief, e.curator, e.goalReview, e.retro, e.check, e.wiki, e.cardSync}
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
	// Actions also take mu; release it before waiting so a cancelled action can finish without a shutdown lock cycle.
	e.mu.Unlock()
	defer joinCaches()
	defer joinTaskCaches()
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
	e.stopped = true
	e.mu.Lock()
	defer e.tickDone()
	defer e.mu.Unlock()
	defer e.stateTouchWaits(map[string][]string{})
	// Collect directly: a stopped engine never admits or reloads project work.
	return e.collectCompleted(ctx)
}
