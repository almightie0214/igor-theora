package engine

import (
	"context"

	"github.com/almightie0214/igor-theora/core/graph"
)

type control struct {
	order     map[taskKey]int64
	seq       map[taskKey]int
	priority  map[string]int
	chains    map[string]int
	scope     map[taskKey]bool
	live      map[taskKey]bool
	continued map[taskKey]bool
	answers   map[taskKey]int64
}

func (c control) allows(r graph.TaskRef) bool {
	return c.live[taskKey{r.GoalID, r.ID}]
}

// Called under mu, after completion collection and before any admission.
func (e *Engine) readControl(ctx context.Context) error {
	return e.readExecution(ctx)
}

// A running task without a job resumes from its runs; an active one occupies a slot and its touches.
func (e *Engine) controlCandidates(ready []graph.TaskRef, running []graph.Task) ([]graph.TaskRef, []graph.Task) {
	var candidates []graph.TaskRef
	var occupied []graph.Task
	for _, task := range running {
		key := taskKey{task.GoalID, task.ID}
		if e.active[key] == nil {
			if e.ctl.allows(ref(task)) {
				candidates = append(candidates, ref(task))
			}
		} else {
			occupied = append(occupied, task)
		}
	}
	for _, r := range ready {
		if e.ctl.allows(r) {
			candidates = append(candidates, r)
		}
	}
	return e.ctl.orderExecution(candidates), occupied
}
