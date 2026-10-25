package engine

import (
	"context"
	"sort"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Contract 1 does not read a project mode or Goal stop flag.
// Comparison selection is only comparison rows, and a comparison stop pauses running arms like any Task.
func (e *Engine) readExecution(ctx context.Context) (bool, error) {
	c, err := e.deps.Store.ExecutionControl(ctx)
	if err != nil || c.Contract != 1 {
		return false, err
	}
	tasks, edges, err := e.graph(ctx)
	if err != nil {
		return true, err
	}
	p := control{execution: true, generation: c.Generation, scope: make(map[taskKey]bool), order: make(map[taskKey]int64), seq: make(map[taskKey]int)}
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return true, err
	}
	positions := make(map[string]int)
	for _, goal := range goals {
		positions[goal.ID] = goal.Priority
	}
	var groups map[string][]graph.TaskRef
	p.priority, groups = graph.PriorityGroups(tasks, edges, positions)
	p.groups = make(map[int][]graph.TaskRef)
	for goal, group := range groups {
		p.groups[positions[goal]] = group
	}
	p.chains = graph.ChainLengths(tasks, edges)
	p.continued = make(map[taskKey]bool)
	var selected []graph.TaskRef
	for i, task := range tasks {
		r := ref(task)
		state, err := e.deps.Store.TaskExecution(ctx, r)
		if err != nil {
			return true, err
		}
		key := taskKey{task.GoalID, task.ID}
		p.scope[key], p.order[key], p.seq[key] = state.Selected, state.FirstRequestOrder, task.Seq
		if state.Selected {
			selected = append(selected, r)
		}
		if task.Status == graph.Running && e.continued[key] != nil && e.active[key] == nil {
			p.continued[key] = true
			tasks[i].Status = graph.ReadyStatus
		}
	}
	p.live = make(map[taskKey]bool)
	for _, r := range graph.ExecutionCandidates(tasks, edges, selected) {
		p.live[taskKey{r.GoalID, r.ID}] = true
	}
	e.ctl = p
	return true, nil
}

// Comparisons remain behind ordinary tasks and never borrow a project's Goal rank.
func (c control) orderExecution(candidates []graph.TaskRef) []graph.TaskRef {
	var project, comparisons []graph.TaskRef
	for _, r := range candidates {
		if r.Isolated {
			comparisons = append(comparisons, r)
		} else {
			project = append(project, r)
		}
	}
	sort.SliceStable(project, func(i, j int) bool {
		x, y := project[i].GoalID+"/"+project[i].ID, project[j].GoalID+"/"+project[j].ID
		if c.priority[x] != c.priority[y] {
			return c.priority[x] > 0 && (c.priority[y] == 0 || c.priority[x] < c.priority[y])
		}
		a, b := taskKey{project[i].GoalID, project[i].ID}, taskKey{project[j].GoalID, project[j].ID}
		if c.continued[a] != c.continued[b] {
			return c.continued[a]
		}
		if c.chains[x] != c.chains[y] {
			return c.chains[x] > c.chains[y]
		}
		if c.order[a] != c.order[b] {
			return c.order[a] < c.order[b]
		}
		return c.seq[a] < c.seq[b]
	})
	return append(project, comparisons...)
}

func (e *Engine) executionReady(tasks []graph.Task, edges []graph.Edge) []graph.TaskRef {
	if !e.ctl.execution {
		return graph.Ready(tasks, edges)
	}
	var selected []graph.TaskRef
	for _, task := range tasks {
		// Keep every ready comparison peer visible; filtering here would make a partially selected pair look complete.
		if task.Compare != "" || e.ctl.scope[taskKey{task.GoalID, task.ID}] {
			selected = append(selected, ref(task))
		}
	}
	return e.ctl.orderExecution(graph.ExecutionCandidates(tasks, edges, selected))
}

// Retry, answer and budget never select a Task, so recheck the durable intent at dispatch, not only at tick read.
func (e *Engine) executionSelected(ctx context.Context, r graph.TaskRef) (bool, error) {
	if !e.ctl.execution {
		return true, nil
	}
	state, err := e.deps.Store.TaskExecution(ctx, r)
	return state.Selected, err
}

// Generation brackets make the row reads one selection; movement holds the group for the next tick, with no retry.
func (e *Engine) executionGroup(ctx context.Context, group []graph.TaskRef) (bool, error) {
	before, err := e.deps.Store.ExecutionControl(ctx)
	if err != nil {
		return false, err
	}
	for _, r := range group {
		selected, err := e.executionSelected(ctx, r)
		if err != nil || !selected {
			return false, err
		}
	}
	after, err := e.deps.Store.ExecutionControl(ctx)
	return err == nil && before.Generation == after.Generation, err
}

// Called with stageMu held so the final plan and its effects share a stage snapshot.
func (e *Engine) admissionPlan(candidates []graph.TaskRef, occupied []graph.Task, limit int, shared []string) graph.AdmissionPlan {
	owners := make([]graph.PriorityOccupant, 0, len(occupied))
	for _, task := range occupied {
		owner := graph.PriorityOccupant{Task: ref(task)}
		if j := e.active[taskKey{task.GoalID, task.ID}]; j != nil {
			j.mu.Lock()
			owner.Started, owner.Stopping = j.started, j.userStop
			owner.CanStop = !j.userStop && !j.switching && j.last.open && j.last.stage == "implement"
			j.mu.Unlock()
		}
		owners = append(owners, owner)
	}
	return graph.PriorityAdmission(candidates, owners, e.ctl.priority, e.ctl.groups, limit, shared)
}

func (e *Engine) holdAdmission(ctx context.Context, plan graph.AdmissionPlan) (graph.AdmissionPlan, error) {
	if len(plan.Stop) == 0 {
		return plan, nil
	}
	if e.beforePriorityPause != nil {
		e.beforePriorityPause()
	}
	valid, err := e.priorityHoldsCurrent(ctx, plan.Hold)
	if err != nil || !valid {
		return graph.AdmissionPlan{}, err
	}
	for _, r := range plan.Stop {
		j := e.active[taskKey{r.GoalID, r.ID}]
		j.mu.Lock()
		j.userStop = true
		j.mu.Unlock()
		j.cancel()
		e.deps.Logger.Info("priority pause", "task", r.GoalID+"/"+r.ID, "waiting", plan.Hold)
	}
	return plan, nil
}

func (e *Engine) priorityHoldsCurrent(ctx context.Context, holds []graph.TaskRef) (bool, error) {
	for _, r := range holds {
		_, allowed, err := e.startEligible(ctx, r, true)
		if err != nil || !allowed {
			return false, err
		}
	}
	current, err := e.deps.Store.ExecutionControl(ctx)
	return err == nil && current.Generation == e.ctl.generation, err
}

func (e *Engine) startPaused(ctx context.Context, task graph.Task) error {
	prior := e.continued[taskKey{task.GoalID, task.ID}]
	var err error
	if prior == nil {
		prior, err = e.restartAttempt(ctx, task)
		if err != nil {
			return err
		}
	}
	if err := e.transition(ctx, task, graph.Event{Kind: graph.ExecutionStarted, AllDependenciesDone: true}); err != nil {
		return err
	}
	task, err = e.deps.Store.Task(ctx, ref(task))
	if err != nil {
		return err
	}
	delete(e.continued, taskKey{task.GoalID, task.ID})
	if prior != nil {
		prior.task = task
	}
	e.launch(ctx, task, prior)
	return nil
}
