package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// TaskMaterial is Studio-owned execution content captured by trusted Bridge from
// the authenticated Flow claim, not from model or caller supplied instructions.
type TaskMaterial struct {
	GoalObjective string
	TaskObjective string
	WorkUnit      json.RawMessage
	Inputs        map[string]InputMaterial
}
type InputMaterial struct {
	Binding json.RawMessage
	Digest  [32]byte
	Payload []byte
	Sources []string
}

// P contains execution rules, not per-attempt identities, observations or usage.
func protectedExecutionSettings(a AdmissionSnapshot) ([]byte, error) {
	var crew map[string]json.RawMessage
	if err := json.Unmarshal(a.Crew, &crew); err != nil {
		return nil, err
	}
	settings := make(map[string]json.RawMessage)
	for _, key := range []string{"Role", "Contract", "Skills", "Tools"} {
		if value, ok := crew[key]; ok {
			settings[key] = value
		}
	}
	return json.Marshal(struct {
		Crew                         map[string]json.RawMessage
		Workspace, Profile, Platform string
	}{settings, a.Execution.Workspace, a.Execution.Profile, a.Execution.Platform})
}

func protectedTaskBase(admission AdmissionSnapshot) ([]byte, error) {
	admission, err := protectedTaskAdmission(admission)
	if err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		Task     *TaskMaterial
		Inputs   json.RawMessage
		Recovery *sessionRecoveryContext `json:",omitempty"`
		Handoff  *WorkSessionHandoff     `json:",omitempty"`
	}{admission.Origin.WorkExecution.Material, admission.Origin.WorkExecution.InputProjection, rebuiltSessionContext(admission), freshSessionHandoff(admission)})
}

func freshSessionHandoff(a AdmissionSnapshot) *WorkSessionHandoff {
	if a.SessionPreparation == nil || !a.SessionPreparation.Fresh || a.SessionSource != nil {
		return nil
	}
	return &a.SessionPreparation.Handoff
}

// Capacity failure cannot omit an unknown effect beyond the first query page.
func (s *Store) materialCapacityEffects(ctx context.Context, c ContextCommand) ([]ToolEffect, error) {
	var out []ToolEffect
	for cursor := ""; ; {
		effects, err := s.ToolEffects(ctx, c.Lane, c.Run, cursor, 100)
		if err != nil {
			return nil, err
		}
		out = append(out, effects...)
		if len(effects) < 100 {
			return out, nil
		}
		cursor = effects[len(effects)-1].Dispatch
	}
}

func validateTaskMaterial(r *WorkExecutionRequest) error {
	if len(r.InputProjection) != 0 {
		return ErrConflict
	}
	if r.Material == nil {
		return ErrConflict
	}
	m := r.Material
	// Objectives are bodies, not identities; preserve Flow's nonblank text verbatim.
	// Admission storage and protected context enforce capacity separately.
	if strings.TrimSpace(m.GoalObjective) == "" || strings.TrimSpace(m.TaskObjective) == "" {
		return ErrConflict
	}
	var node struct{ ID string }
	if json.Unmarshal(m.WorkUnit, &node) != nil || node.ID != r.WorkUnit || !validIdentityText(r.WorkUnit) {
		return ErrConflict
	}
	var bindings map[string]json.RawMessage
	if json.Unmarshal(r.Inputs, &bindings) != nil || len(bindings) != len(m.Inputs) {
		return ErrConflict
	}
	return validateInputMaterials(bindings, m.Inputs)
}

func validateInputMaterials(bindings map[string]json.RawMessage, inputs map[string]InputMaterial) error {
	for port, input := range inputs {
		var expected, actual any
		if json.Unmarshal(bindings[port], &expected) != nil || json.Unmarshal(input.Binding, &actual) != nil {
			return ErrConflict
		}
		left, _ := json.Marshal(expected)
		right, _ := json.Marshal(actual)
		if string(left) != string(right) || input.Payload == nil || len(input.Payload) > 1048576 || sha256.Sum256(input.Payload) != input.Digest {
			return ErrConflict
		}
	}
	return nil
}

func protectedTaskAdmission(a AdmissionSnapshot) (AdmissionSnapshot, error) {
	if a.Review != nil {
		request := reviewerWorkExecutionRequest(*a.Origin.WorkExecution, a.Review.Specification)
		a.Origin.WorkExecution = &request
	}
	material := a.Origin.WorkExecution.Material
	if material == nil {
		return a, ErrContextCapacity
	}
	copyMaterial := *material
	var crew struct{ Tools []string }
	if err := json.Unmarshal(a.Crew, &crew); err != nil {
		return a, err
	}
	projections := make(map[string]any)
	for port, input := range material.Inputs {
		if sha256.Sum256(input.Payload) != input.Digest {
			return a, ErrConflict
		}
		size := len(input.Payload)
		excerpt := input.Payload[:min(size, 2048)]
		for len(excerpt) > 0 && !utf8.Valid(excerpt) {
			excerpt = excerpt[:len(excerpt)-1]
		}
		if size > len(excerpt) && !slices.Contains(crew.Tools, "source.read") {
			return a, ErrContextCapacity
		}
		projections[port] = struct {
			Binding   json.RawMessage
			Digest    [32]byte
			Sources   []string
			Size      int
			Text      string
			ExactOpen string
		}{input.Binding, input.Digest, input.Sources, size, string(excerpt), fmt.Sprintf("source.read Source=input:%s (same Run; bounded Offset/Limit)", port)}
	}
	raw, err := json.Marshal(projections)
	if err != nil {
		return a, err
	}
	// Keep payload bytes only in durable admission, never in the provider envelope.
	copyMaterial.Inputs = nil
	request := *a.Origin.WorkExecution
	request.Material = &copyMaterial
	request.InputProjection = raw
	a.Origin.WorkExecution = &request
	return a, nil
}
