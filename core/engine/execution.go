package engine

import (
	"context"
	"errors"
	"sort"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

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
	positions, err := e.deps.Store.GoalPriorities(ctx)
	if err != nil {
		return err
	}
	p.priority, _ = graph.PriorityGroups(tasks, edges, positions)
	p.chains = graph.ChainLengths(tasks, edges)
	p.continued = make(map[taskKey]bool)
	p.answers = make(map[taskKey]int64)
	if err := e.readAnswerCandidates(ctx, tasks, p.answers); err != nil {
		return err
	}
	selections, err := e.deps.Store.TaskSelections(ctx)
	if err != nil {
		return err
	}
	var selected []graph.TaskRef
	for i, task := range tasks {
		r := ref(task)
		key := taskKey{task.GoalID, task.ID}
		state, ok := selections[[2]string{task.GoalID, task.ID}]
		if !ok {
			return store.ErrTaskNotFound
		}
		p.scope[key], p.order[key], p.seq[key] = state.Selected, state.FirstRequestOrder, task.Seq
		if state.Selected {
			selected = append(selected, r)
		}
		if task.Status == graph.Running && e.active[key] == nil {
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

func (c control) orderExecution(candidates []graph.TaskRef) []graph.TaskRef {
	ordered := append([]graph.TaskRef(nil), candidates...)
	sort.SliceStable(ordered, func(i, j int) bool {
		x, y := ordered[i].GoalID+"/"+ordered[i].ID, ordered[j].GoalID+"/"+ordered[j].ID
		if c.priority[x] != c.priority[y] {
			return c.priority[x] > 0 && (c.priority[y] == 0 || c.priority[x] < c.priority[y])
		}
		a, b := taskKey{ordered[i].GoalID, ordered[i].ID}, taskKey{ordered[j].GoalID, ordered[j].ID}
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
		if e.ctl.scope[taskKey{task.GoalID, task.ID}] {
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

func (e *Engine) startPaused(ctx context.Context, task graph.Task) error {
	if task.PauseReason == graph.AnswerWait {
		input, err := e.deps.Store.AnswerWaitInput(ctx, ref(task))
		if err != nil || input == 0 {
			return err
		}
	}
	prior, err := e.resume(ctx, task)
	if err != nil {
		return err
	}
	if e.pendingSwitch() && !implementEntry(prior) {
		return nil
	}
	if started, err := e.startTransition(ctx, task, graph.Event{Kind: graph.ExecutionStarted, AllDependenciesDone: true}); err != nil || !started {
		if errors.Is(err, graph.ErrTransitionNotAllowed) {
			return nil
		}
		return err
	}
	task, err = e.deps.Store.Task(ctx, ref(task))
	if err != nil {
		return err
	}
	if prior != nil {
		prior.task = task
	}
	e.launch(ctx, task, prior)
	return nil
}
