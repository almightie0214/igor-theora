package bridge

import (
	"fmt"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// compileAuthoringRevision is the one positional conversion boundary. Stable
// local keys preserve meaning through edits and reordering; a deleted referenced
// key is an error, never silently interpreted as another Task at its position.
func compileAuthoringRevision(revision studio.AuthoringRevision, registration, decision, target, authority string) (flow.PublishCommand, []AuthoringFieldError) {
	draft := GoalDraft{Project: flow.ProjectKey(revision.Project), RegistrationKey: registration,
		Title: revision.Draft.Goal.Title, Description: revision.Draft.Goal.Description, Template: "development"}
	positions := make(map[string]int, len(revision.Draft.Tasks))
	var fields []AuthoringFieldError
	for i, task := range revision.Draft.Tasks {
		if _, exists := positions[task.Key]; exists || task.Key == "" {
			fields = append(fields, AuthoringFieldError{fmt.Sprintf("Tasks.%d.Key", i), "Task key must be unique and nonempty."})
		}
		positions[task.Key] = i
	}
	for i, task := range revision.Draft.Tasks {
		compiled := GoalDraftTask{Title: task.Title, Content: task.Content}
		for _, key := range task.Predecessors {
			position, found := positions[key]
			if !found {
				fields = append(fields, AuthoringFieldError{fmt.Sprintf("Tasks.%d.Predecessors", i), "Referenced Task no longer exists: " + key})
				continue
			}
			compiled.Predecessors = append(compiled.Predecessors, position)
		}
		draft.Tasks = append(draft.Tasks, compiled)
	}
	if len(fields) != 0 {
		return flow.PublishCommand{}, fields
	}
	command, fields := authorGoal(draft, target, authority)
	if len(fields) != 0 {
		return command, fields
	}
	command.Bundle.AuthoringOrigin = &flow.AuthoringOrigin{Case: revision.Case, Revision: revision.Revision, Digest: revision.Digest, Decision: decision}
	if err := flow.ValidateBundle(command.Project, command.Bundle); err != nil {
		return flow.PublishCommand{}, []AuthoringFieldError{{"Source", "Exact authoring revision and Decision are required."}}
	}
	return command, nil
}
