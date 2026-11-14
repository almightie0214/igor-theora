package graph

import (
	"encoding/json"
	"slices"
	"strings"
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
	ID      string          `json:"id"`
	Title   string          `json:"title"`
	Spec    string          `json:"spec"`
	Deps    []string        `json:"deps"`
	Touches []string        `json:"touches"`
	Allowed []string        `json:"allowed,omitempty"`
	Checks  [][]string      `json:"checks,omitempty"`
	Brief   json.RawMessage `json:"brief,omitempty"`
}

// FormatGoalCard formats the editable Goal card printed by goal show.
func FormatGoalCard(goal Goal, tasks []Task, edges []Edge) (string, error) {
	card := goalCard{goal.ID, goal.Title, goal.Summary, goal.DefectOf, goal.RelatedGoals, goal.Spec, goal.Design, goalCardTasks(tasks, edges)}
	var out strings.Builder
	encoder := json.NewEncoder(&out)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(card); err != nil {
		return "", err
	}
	return out.String(), nil
}

func goalCardTasks(tasks []Task, edges []Edge) []goalTask {
	slices.SortFunc(tasks, func(a, b Task) int { return a.Seq - b.Seq })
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
		cards = append(cards, goalTask{task.ID, task.Title, task.Spec, deps, task.Touches, task.Allowed, task.Checks, json.RawMessage(task.Brief)})
	}
	return cards
}
