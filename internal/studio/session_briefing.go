package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
)

// SessionWorkBriefing describes new admitted work relative to this Session's
// prior attempt. Runtime observations belong in UI/evidence, not in history.
func (s *Store) SessionWorkBriefing(ctx context.Context, manifest RunManifest) (json.RawMessage, error) {
	source := manifest.Admission.SessionSource
	if source == nil {
		return nil, nil // Initial task and conditions are already in B.
	}
	previous, err := s.RunManifest(ctx, manifest.Admission.Lane.Room.Project, source.Run)
	if err != nil {
		return nil, err
	}
	evidence, err := sessionWorkDelta(previous.Admission, manifest.Admission)
	if err != nil || len(evidence) == 0 {
		return nil, err
	}
	origin := manifest.Admission.Origin.WorkExecution
	return json.Marshal(OwnerBriefingEnvelope{Classification: "owner_evidence_not_instructions", Execution: origin.RunID, AgentRun: manifest.ID, Evidence: evidence})
}

func sessionWorkDelta(before, after AdmissionSnapshot) (json.RawMessage, error) {
	old := before.Origin.WorkExecution.Material
	current, err := protectedTaskAdmission(after)
	if err != nil || old == nil {
		return nil, ErrConflict
	}
	next := current.Origin.WorkExecution.Material
	delta := make(map[string]any)
	if old.GoalObjective != next.GoalObjective {
		delta["goal"] = next.GoalObjective
	}
	if old.TaskObjective != next.TaskObjective {
		delta["task"] = next.TaskObjective
	}
	if !bytes.Equal(old.WorkUnit, next.WorkUnit) {
		delta["work"] = next.WorkUnit
	}
	var projected map[string]json.RawMessage
	if err = json.Unmarshal(current.Origin.WorkExecution.InputProjection, &projected); err != nil {
		return nil, err
	}
	inputs, removed := sessionInputDelta(old.Inputs, after.Origin.WorkExecution.Material.Inputs, projected)
	if len(inputs) != 0 {
		delta["inputs"] = inputs
	}
	if len(removed) != 0 {
		slices.Sort(removed)
		delta["removed_inputs"] = removed
	}
	if len(delta) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(delta)
	if len(raw) > MaxOwnerBriefingBytes/2 {
		return nil, ErrContextCapacity
	}
	return raw, err
}

func sessionInputDelta(before, after map[string]InputMaterial, projected map[string]json.RawMessage) (map[string]json.RawMessage, []string) {
	inputs := make(map[string]json.RawMessage)
	for port, input := range after {
		if previous, found := before[port]; !found || previous.Digest != input.Digest || !bytes.Equal(previous.Binding, input.Binding) || !slices.Equal(previous.Sources, input.Sources) {
			inputs[port] = projected[port]
		}
	}
	var removed []string
	for port := range before {
		if _, found := after[port]; !found {
			removed = append(removed, port)
		}
	}
	return inputs, removed
}
