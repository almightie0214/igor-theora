package studio

import "encoding/json"

// Budget assessment receives readable task content with the immutable input
// binding, digest and source references retained for attribution.
type tokenTaskEvidence struct {
	GoalObjective, TaskObjective string
	WorkUnit                     json.RawMessage
	Inputs                       map[string]tokenInputEvidence
}

type tokenInputEvidence struct {
	Binding json.RawMessage
	Digest  [32]byte
	Payload string
	Sources []string
}

func tokenTaskContext(task *TaskMaterial) *tokenTaskEvidence {
	if task == nil {
		return nil
	}
	out := &tokenTaskEvidence{GoalObjective: task.GoalObjective, TaskObjective: task.TaskObjective, WorkUnit: task.WorkUnit, Inputs: make(map[string]tokenInputEvidence)}
	for name, input := range task.Inputs {
		out.Inputs[name] = tokenInputEvidence{Binding: input.Binding, Digest: input.Digest, Payload: string(input.Payload), Sources: input.Sources}
	}
	return out
}
