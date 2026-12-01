package engine

import (
	"errors"

	"github.com/almightie0214/igor-theora/core/graph"
)

func (a designActions) GoalShow(id string, design bool) (string, error) {
	goal, tasks, edges, err := a.e.deps.Store.GoalCard(a.ctx, id)
	if err != nil {
		return "", err
	}
	if design {
		return goal.Design, nil
	}
	return graph.FormatGoalCard(goal, tasks, edges)
}

func (a designActions) ProjectList() (string, error) {
	if a.e.deps.ProjectList == nil {
		return "", errors.New("project list unavailable")
	}
	return a.e.deps.ProjectList(a.ctx)
}
