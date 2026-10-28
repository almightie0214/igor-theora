package graph

import "fmt"

type Width struct {
	Tasks, Chain, Start, ReviewDeps int
}

// GraphWidth describes a single Goal's validated registration DAG, excluding
// goal-review from its task count and local paths. Tasks are not yet started.
func GraphWidth(goal string, tasks []Task, edges []Edge) Width {
	var width Width
	var localTasks []Task
	var localEdges []Edge
	incoming := make(map[string]bool)
	for _, edge := range edges {
		incoming[edge.To] = true
		if edge.SourceGoal() == goal {
			localEdges = append(localEdges, edge)
		} else if edge.From == "goal-review" {
			width.ReviewDeps++
		}
	}
	for _, task := range tasks {
		if task.ID == "goal-review" {
			continue
		}
		localTasks = append(localTasks, task)
		width.Tasks++
		if !incoming[task.ID] {
			width.Start++
		}
	}
	for _, length := range ChainLengths(localTasks, localEdges) {
		width.Chain = max(width.Chain, length+1)
	}
	return width
}

func (w Width) Warn() bool {
	return w.Tasks >= 2 && w.Chain == w.Tasks || w.ReviewDeps > 0
}

func (w Width) String() string {
	return fmt.Sprintf("width: tasks %d chain %d start %d review-deps %d", w.Tasks, w.Chain, w.Start, w.ReviewDeps)
}
