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

// Jobless running tasks remain candidates; only live jobs consume slots.
// startableCandidates separately preserves every running task's path occupancy.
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

func (e *Engine) startableCandidates(candidates []graph.TaskRef, running, occupied []graph.Task, shared []string) []graph.TaskRef {
	var idle []graph.TaskRef
	resuming := make(map[taskKey]bool)
	for _, task := range running {
		key := taskKey{task.GoalID, task.ID}
		if e.active[key] == nil {
			idle = append(idle, ref(task))
			resuming[key] = true
		}
	}
	// New starts cannot bypass idle reservations. Resumes compete in candidate
	// order below: shared_paths changes can leave overlapping idle owners, so
	// filtering them against one another would prevent every owner from running.
	// Startable excludes live jobs and previously selected candidates for both.
	waits := graph.TouchWaits(candidates, idle, shared)
	var unblocked []graph.TaskRef
	for _, task := range candidates {
		if resuming[taskKey{task.GoalID, task.ID}] || len(waits[task.GoalID+"/"+task.ID]) == 0 {
			unblocked = append(unblocked, task)
		}
	}
	return graph.Startable(unblocked, occupied, shared)
}
