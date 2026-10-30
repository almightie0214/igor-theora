package engine

import (
	"context"
	"errors"
	"sort"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Comparison selection is only comparison rows, and a comparison stop pauses running arms like any Task.
func (e *Engine) readExecution(ctx context.Context) error {
	_, err := e.deps.Store.ExecutionControl(ctx)
	if err != nil {
		return err
	}
	tasks, edges, err := e.graph(ctx)
	if err != nil {
		return err
	}
	p := control{scope: make(map[taskKey]bool), order: make(map[taskKey]int64), seq: make(map[taskKey]int)}
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return err
	}
	positions := make(map[string]int)
	for _, goal := range goals {
		positions[goal.ID] = goal.Priority
	}
	p.priority, _ = graph.PriorityGroups(tasks, edges, positions)
	p.chains = graph.ChainLengths(tasks, edges)
	p.continued = make(map[taskKey]bool)
	p.answers = make(map[taskKey]int64)
	if err := e.readAnswerCandidates(ctx, tasks, p.answers); err != nil {
		return err
	}
	var selected []graph.TaskRef
	for i, task := range tasks {
		r := ref(task)
		state, err := e.deps.Store.TaskExecution(ctx, r)
		if err != nil {
			return err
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
	return nil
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
	ordered := append(project, comparisons...)
	sort.SliceStable(ordered, func(i, j int) bool {
		a := c.answers[taskKey{ordered[i].GoalID, ordered[i].ID}]
		b := c.answers[taskKey{ordered[j].GoalID, ordered[j].ID}]
		return a != 0 && (b == 0 || a < b)
	})
	return ordered
}

func (e *Engine) executionReady(tasks []graph.Task, edges []graph.Edge) []graph.TaskRef {
	var selected []graph.TaskRef
	for _, task := range tasks {
		if task.Status == graph.Paused && task.PauseReason == graph.AnswerWait && e.ctl.answers[taskKey{task.GoalID, task.ID}] == 0 {
			continue
		}
		// Keep every ready comparison peer visible; filtering here would make a partially selected pair look complete.
		if task.Compare != "" || e.ctl.scope[taskKey{task.GoalID, task.ID}] {
			selected = append(selected, ref(task))
		}
	}
	return e.ctl.orderExecution(graph.ExecutionCandidates(tasks, edges, selected))
}

// Retry, answer and budget never select a Task, so recheck the durable intent at dispatch, not only at tick read.
func (e *Engine) executionSelected(ctx context.Context, r graph.TaskRef) (bool, error) {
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

func (e *Engine) startPaused(ctx context.Context, task graph.Task) error {
	prior := e.continued[taskKey{task.GoalID, task.ID}]
	var err error
	if prior == nil {
		prior, err = e.restartAttempt(ctx, task)
		if err != nil {
			return e.choiceEntryError(task, err)
		}
	}
	if e.pendingSwitch() && !implementEntry(prior) {
		return nil
	}
	kind := graph.ExecutionStarted
	if task.PauseReason == graph.AnswerWait {
		input, err := e.deps.Store.AnswerWaitInput(ctx, ref(task))
		if err != nil || input == 0 {
			return err
		}
		kind = graph.Answer
	}
	if err := e.transition(ctx, task, graph.Event{Kind: kind, AllDependenciesDone: true}); err != nil {
		if errors.Is(err, graph.ErrTransitionNotAllowed) {
			return nil
		}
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
