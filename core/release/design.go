package release

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func designChanged() error {
	return &agent.RunError{Failure: string(graph.Interrupted), Cause: errors.New("Goal design changed during landing; validate the updated Goal head")}
}

// DesignUpdated distinguishes an omitted design from an explicit change to an
// empty design. UpdateGoal already records changed Goal fields on Task runs;
// inspect every Task because a later landing may belong to an added fix Task.
func (rn *Runner) DesignUpdated(ctx context.Context, goal string) (bool, error) {
	tasks, err := rn.Store.Tasks(ctx, goal)
	if err != nil {
		return false, err
	}
	for _, task := range tasks {
		logs, err := rn.Store.TaskLog(ctx, graph.TaskRef{GoalID: goal, ID: task.ID}, 0, 0, 0)
		if err != nil {
			return false, err
		}
		for _, log := range logs {
			if designUpdateNote(log.Events) {
				return true, nil
			}
		}
	}
	return false, nil
}

func designUpdateNote(events []store.Event) bool {
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note struct {
			Action struct {
				Name    string `json:"action"`
				Changed struct {
					Goal map[string]json.RawMessage `json:"goal"`
				} `json:"changed"`
			} `json:"operator_action"`
		}
		if json.Unmarshal([]byte(event.Payload), &note) == nil && note.Action.Name == "update_goal" {
			if _, ok := note.Action.Changed.Goal["design"]; ok {
				return true
			}
		}
	}
	return false
}

// The card and the gated tree must describe the same registered design, including
// updates accepted after selection or during gate/review. An empty card with no
// design update leaves the repository's file alone. Landing also compares the
// original card bytes atomically after push. CRLF/LF is equivalent here, but never
// changes the Store snapshot.
func (rn *Runner) designInput(ctx context.Context, r *Run, design string) error {
	data, err := rn.Git.FileAt(ctx, r.Candidate, "docs/design/"+r.Task.GoalID+".md")
	if err != nil && !errors.Is(err, gitops.ErrFileNotFound) {
		return gitFailure(err)
	}
	if strings.ReplaceAll(string(data), "\r\n", "\n") != strings.ReplaceAll(design, "\r\n", "\n") {
		if design != "" {
			return designChanged()
		}
		updated, err := rn.DesignUpdated(ctx, r.Task.GoalID)
		if err != nil {
			return err
		}
		if updated {
			return designChanged()
		}
	}
	r.Result.Design = design
	return nil
}
