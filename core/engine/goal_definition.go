package engine

import (
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/graph"
)

type goalTaskDefinition struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Spec    string   `json:"spec"`
	Deps    []string `json:"deps"`
	Touches []string `json:"touches"`
	Allowed []string `json:"allowed"`
}

type registeredGoal struct{ Title, Spec, JSON, Design string }

func (e *Engine) goalDefinition(ctx context.Context, id string) (registeredGoal, error) {
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return registeredGoal{}, err
	}
	var goal graph.Goal
	for _, g := range goals {
		if g.ID == id {
			goal = g
		}
	}
	tasks, err := e.deps.Store.Tasks(ctx, id)
	if err != nil {
		return registeredGoal{}, err
	}
	edges, err := e.deps.Store.Edges(ctx, id)
	if err != nil {
		return registeredGoal{}, err
	}
	definitions := make([]goalTaskDefinition, 0, len(tasks))
	for _, task := range tasks {
		def := goalTaskDefinition{ID: task.ID, Title: task.Title, Spec: task.Spec, Touches: task.Touches, Allowed: task.Allowed, Deps: []string{}}
		if def.Touches == nil {
			def.Touches = []string{}
		}
		if def.Allowed == nil {
			def.Allowed = []string{}
		}
		for _, edge := range edges {
			if edge.GoalID == task.GoalID && edge.To == task.ID {
				dep := edge.From
				if edge.SourceGoal() != task.GoalID {
					dep = edge.SourceGoal() + "/" + dep
				}
				def.Deps = append(def.Deps, dep)
			}
		}
		definitions = append(definitions, def)
	}
	data, err := json.MarshalIndent(map[string]any{"id": goal.ID, "title": goal.Title, "spec": goal.Spec, "related_goals": goal.RelatedGoals, "tasks": definitions}, "", "  ")
	return registeredGoal{goal.Title, goal.Spec, string(data), goal.Design}, err
}
