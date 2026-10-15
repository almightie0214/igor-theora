package engine

import (
	"context"
	"sort"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Contract 1 does not interpret the old project mode or Goal stop flag. Compare
// adapters select only comparison Task rows; project selection excludes them.
func (e *Engine) readExecution(ctx context.Context) (bool, error) {
	c, err := e.deps.Store.ExecutionControl(ctx)
	if err != nil || c.Contract != 1 {
		return false, err
	}
	tasks, edges, err := e.graph(ctx)
	if err != nil {
		return true, err
	}
	p := control{execution: true, scope: make(map[taskKey]bool), order: make(map[taskKey]int64), seq: make(map[taskKey]int)}
	var selected []graph.TaskRef
	for i, task := range tasks {
		r := ref(task)
		state, err := e.deps.Store.TaskExecution(ctx, r)
		if err != nil {
			return true, err
		}
		key := taskKey{task.GoalID, task.ID}
		p.scope[key], p.order[key], p.seq[key] = state.Selected, state.FirstRequestOrder, task.Seq
		// Comparison stop drains work already started, including a process
		// continuation. Ordinary Task stop never grants that permission.
		if state.Selected || (r.Isolated && task.Status == graph.Running) {
			selected = append(selected, r)
		}
		if task.Status == graph.Running && e.continued[key] != nil && e.active[key] == nil {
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

// Only ordinary tasks use project request order. Comparison candidates retain
// their own continued/group ordering and never borrow a project's Goal order.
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
		a, b := taskKey{project[i].GoalID, project[i].ID}, taskKey{project[j].GoalID, project[j].ID}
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
		// Keep every ready comparison peer visible to compareGroups. Filtering
		// selection here would make a partially selected pair look complete.
		if task.Compare != "" || e.ctl.scope[taskKey{task.GoalID, task.ID}] {
			selected = append(selected, ref(task))
		}
	}
	return e.ctl.orderExecution(graph.ExecutionCandidates(tasks, edges, selected))
}

// Retry, answer and budget actions may change lifecycle state, but they never
// select a Task. Recheck the durable intent at dispatch, not only at tick read.
func (e *Engine) executionSelected(ctx context.Context, r graph.TaskRef) (bool, error) {
	if !e.ctl.execution {
		return true, nil
	}
	state, err := e.deps.Store.TaskExecution(ctx, r)
	if err != nil || state.Selected || !r.Isolated {
		return state.Selected, err
	}
	task, err := e.deps.Store.Task(ctx, r)
	return task.Status == graph.Running, err
}

// Generation brackets make the separate row reads one consistent selection
// decision. Movement holds the group for the next tick; there is no retry.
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
