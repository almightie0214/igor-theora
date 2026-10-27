package engine

import (
	"context"

	"github.com/almightie0214/igor-theora/core/graph"
)

type control struct {
	generation int64
	groups     map[int][]graph.TaskRef
	order      map[taskKey]int64
	seq        map[taskKey]int
	priority   map[string]int
	chains     map[string]int
	scope      map[taskKey]bool
	live       map[taskKey]bool
	continued  map[taskKey]bool
}

func (c control) allows(r graph.TaskRef) bool {
	return c.live[taskKey{r.GoalID, r.ID}]
}

// Called under mu, after completion collection and before any admission.
func (e *Engine) readControl(ctx context.Context) error {
	return e.readExecution(ctx)
}

// A suspended running task occupies neither a slot nor touches; an allowed one precedes new tasks in the one greedy pass.
func (e *Engine) controlCandidates(ready []graph.TaskRef, running []graph.Task) ([]graph.TaskRef, []graph.Task) {
	var candidates []graph.TaskRef
	var occupied []graph.Task
	for _, task := range running {
		key := taskKey{task.GoalID, task.ID}
		if e.continued[key] != nil && e.active[key] == nil {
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
