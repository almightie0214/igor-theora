package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"slices"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type goalCard struct {
	ID           string     `json:"id"`
	Title        string     `json:"title"`
	Summary      string     `json:"summary"`
	DefectOf     string     `json:"defect_of,omitempty"`
	RelatedGoals []string   `json:"related_goals"`
	Spec         string     `json:"spec"`
	Design       string     `json:"design"`
	Tasks        []goalTask `json:"tasks"`
}

type goalTask struct {
	ID            string          `json:"id"`
	Title         string          `json:"title"`
	Spec          string          `json:"spec"`
	Deps          []string        `json:"deps"`
	Touches       []string        `json:"touches"`
	Allowed       []string        `json:"allowed,omitempty"`
	Checks        [][]string      `json:"checks,omitempty"`
	SwitchOnMerge bool            `json:"switch_on_merge,omitempty"`
	Brief         json.RawMessage `json:"brief,omitempty"`
}

func goalShowCommand(ctx context.Context, project, text string, out io.Writer) (code int, err error) {
	s, err := store.OpenReadOnly(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return 1, err
	}
	defer func() {
		err = errors.Join(err, s.Close())
		if code == 0 && err != nil {
			code = 1
		}
	}()
	id, err := resolveGoalArg(ctx, s, goalNumbers(project), text)
	if err != nil {
		return commandCode(err), err
	}
	goals, err := s.Goals(ctx)
	if err != nil {
		return 1, err
	}
	if !slices.ContainsFunc(goals, func(g graph.Goal) bool { return g.ID == id }) {
		return 2, &unknownSeq{message: "unknown goal " + text}
	}
	goal, tasks, edges, err := s.GoalCard(ctx, id)
	if err != nil {
		return 1, err
	}
	card := goalCard{goal.ID, goal.Title, goal.Summary, goal.DefectOf, goal.RelatedGoals, goal.Spec, goal.Design, goalCardTasks(tasks, edges)}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	err = encoder.Encode(card)
	return resultCode(err), err
}

func goalCardTasks(tasks []graph.Task, edges []graph.Edge) []goalTask {
	slices.SortFunc(tasks, func(a, b graph.Task) int { return a.Seq - b.Seq })
	cards := make([]goalTask, 0, len(tasks))
	for _, task := range tasks {
		deps := []string{}
		for _, edge := range edges {
			if edge.GoalID != task.GoalID || edge.To != task.ID {
				continue
			}
			dep := edge.From
			if edge.SourceGoal() != task.GoalID {
				dep = edge.SourceGoal() + "/" + dep
			}
			deps = append(deps, dep)
		}
		slices.Sort(deps)
		cards = append(cards, goalTask{task.ID, task.Title, task.Spec, deps, task.Touches, task.Allowed, task.Checks, task.SwitchOnMerge, json.RawMessage(task.Brief)})
	}
	return cards
}
