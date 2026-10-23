package engine

import (
	"context"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type control struct {
	execution  bool
	generation int64
	groups     map[int][]graph.TaskRef
	order      map[taskKey]int64
	seq        map[taskKey]int
	priority   map[string]int
	chains     map[string]int
	mode       string
	scope      map[taskKey]bool
	live       map[taskKey]bool
	continued  map[taskKey]bool
	stopped    map[string]bool
	reason     string
}

type controlBusy struct {
	active, continued int
	reads             bool
}

func (c control) allows(r graph.TaskRef, continued bool) bool {
	if c.execution {
		return c.live[taskKey{r.GoalID, r.ID}]
	}
	if !continued && c.stopped[r.GoalID] {
		return false
	}
	switch c.mode {
	case store.ControlRunning:
		return true
	case store.ControlUntil:
		if continued {
			return c.scope[taskKey{r.GoalID, r.ID}]
		}
		return c.live[taskKey{r.GoalID, r.ID}]
	case store.ControlDraining:
		return continued
	default:
		return false
	}
}

func (c control) ancillary() bool {
	return c.execution || c.mode == store.ControlRunning || c.mode == store.ControlUntil
}

// Draining becomes stopped only when no attempt and no Maestro, curator or Goal review remain, not when the until scope is merely empty.
func controlPlan(c store.RunControl, tasks []graph.Task, edges []graph.Edge, busy controlBusy, stopped map[string]bool) (control, string) {
	p := control{mode: c.Mode, stopped: stopped}
	if c.Mode == store.ControlUntil {
		boundary, found := controlBoundary(c.Target, tasks)
		p.scope, p.live = make(map[taskKey]bool), make(map[taskKey]bool)
		if found {
			scope := graph.UpTo(tasks, edges, boundary)
			for _, r := range scope {
				p.scope[taskKey{r.GoalID, r.ID}] = true
			}
			for _, r := range graph.LiveScope(scope, tasks, stopped) {
				p.live[taskKey{r.GoalID, r.ID}] = true
			}
		}
		if len(p.live) == 0 {
			p.mode, p.reason = store.ControlDraining, "until reached"
			if !found {
				p.reason = "until target missing"
			}
		}
	}
	if p.mode == store.ControlDraining && busy.active == 0 && busy.continued == 0 && !busy.reads {
		p.mode, p.reason = store.ControlStopped, "drained"
	}
	if p.mode != c.Mode {
		return p, p.mode
	}
	return p, ""
}

func controlBoundary(target string, tasks []graph.Task) (int, bool) {
	goal, id, hasTask := strings.Cut(target, "/")
	boundary, found := 0, false
	for _, task := range tasks {
		if task.GoalID != goal || (hasTask && task.ID != id) {
			continue
		}
		found = true
		boundary = max(boundary, task.Seq)
	}
	return boundary, found
}

// Called under mu, after completion collection and before any admission.
func (e *Engine) readControl(ctx context.Context) error {
	if handled, err := e.readExecution(ctx); handled || err != nil {
		return err
	}
	return e.readProjectControl(ctx)
}

func (e *Engine) readProjectControl(ctx context.Context) error {
	c, err := e.deps.Store.RunControl(ctx)
	if err != nil {
		return err
	}
	if e.afterControlRead != nil {
		e.afterControlRead()
	}
	var tasks []graph.Task
	var edges []graph.Edge
	if c.Mode == store.ControlUntil {
		tasks, edges, err = e.graph(ctx)
		if err != nil {
			return err
		}
	}
	busy := controlBusy{active: len(e.active), reads: e.maestro != nil || e.curator != nil || e.goalReview != nil}
	for key := range e.continued {
		if e.active[key] == nil {
			busy.continued++
		}
	}
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return err
	}
	stopped := make(map[string]bool)
	for _, g := range goals {
		if g.Stopped {
			stopped[g.ID] = true
		}
	}
	var next string
	e.ctl, next = controlPlan(c, tasks, edges, busy, stopped)
	if next == "" {
		return nil
	}
	changed, err := e.deps.Store.SetRunControl(ctx, store.RunControl{Mode: next}, &c)
	if err != nil {
		return err
	}
	if changed {
		e.deps.Logger.Info("run control", "mode", next, "reason", e.ctl.reason)
	}
	return nil
}

// A suspended running task occupies neither a slot nor touches; an allowed one precedes new tasks in the one greedy pass.
func (e *Engine) controlCandidates(ready []graph.TaskRef, running []graph.Task) ([]graph.TaskRef, []graph.Task) {
	var candidates []graph.TaskRef
	var occupied []graph.Task
	for _, task := range running {
		key := taskKey{task.GoalID, task.ID}
		if e.continued[key] != nil && e.active[key] == nil {
			if e.ctl.allows(ref(task), true) {
				candidates = append(candidates, ref(task))
			}
		} else {
			occupied = append(occupied, task)
		}
	}
	for _, r := range ready {
		if e.ctl.allows(r, false) {
			candidates = append(candidates, r)
		}
	}
	if e.ctl.execution {
		candidates = e.ctl.orderExecution(candidates)
	}
	return candidates, occupied
}
