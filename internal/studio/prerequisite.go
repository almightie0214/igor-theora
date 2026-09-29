package studio

import (
	"encoding/json"
	"reflect"
	"strings"
)

type MissingPrerequisiteReport struct{ Reason, Resume string }

func validateMissingPrerequisite(report *MissingPrerequisiteReport) error {
	for _, value := range []string{report.Reason, report.Resume} {
		if strings.TrimSpace(value) == "" {
			return invalidSubmission("$.stop.missing_prerequisite", "non-empty reason and resume", "missing-prerequisite evidence is incomplete")
		}
	}
	return nil
}

// The trusted Flow claim carries the precise extra input binding. Preserve all
// original inputs; no model output or arbitrary changed input permits resume.
func prerequisiteSessionInputs(q WorkExecutionRequest, previous WorkExecutionRequest) bool {
	if q.Material == nil {
		return false
	}
	var node struct {
		PrerequisiteContinuation *struct{ SourceRun, Command, WorkUnit, Input string }
	}
	if json.Unmarshal(q.Material.WorkUnit, &node) != nil || node.PrerequisiteContinuation == nil {
		return false
	}
	p := node.PrerequisiteContinuation
	if p.SourceRun != previous.RunID || q.ContinuationRun != p.SourceRun || p.Command == "" || p.WorkUnit == "" || p.Input != "prerequisite" {
		return false
	}
	return prerequisiteInputAddition(q.Inputs, previous.Inputs, p.Input)
}

func prerequisiteInputAddition(current, previous json.RawMessage, input string) bool {
	var next, old map[string]json.RawMessage
	if json.Unmarshal(current, &next) != nil || json.Unmarshal(previous, &old) != nil || len(next) != len(old)+1 {
		return false
	}
	for key, value := range old {
		if !reflect.DeepEqual(next[key], value) {
			return false
		}
	}
	var added struct {
		ID, ProducerRun, Type string
	}
	return json.Unmarshal(next[input], &added) == nil && added.ID != "" && added.ProducerRun != "" && added.Type == "flow.development.implementation"
}
