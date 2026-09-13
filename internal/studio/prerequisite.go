package studio

import (
	"encoding/json"
	"reflect"
	"strings"
)

type MissingPrerequisiteReport struct{ Reason, Resume, After string }

func validateMissingPrerequisite(o *LoopOutput, contract string) error {
	if contract != "implementation_result" || o.Reference != "" || o.Verdict != "" || o.Findings != nil || len(o.Submission) != 0 || len(o.Dispositions) != 0 {
		return ErrConflict
	}
	for _, value := range []string{o.Blocked.Reason, o.Blocked.Resume, o.Blocked.After} {
		if strings.TrimSpace(value) == "" {
			return ErrConflict
		}
	}
	return nil
}

// The trusted Flow claim carries the precise extra input binding. Preserve all
// original inputs; no model output or arbitrary changed input permits resume.
func prerequisiteSessionInputs(q NodeRunRequest, previous NodeRunRequest) bool {
	if q.Material == nil {
		return false
	}
	var node struct {
		PrerequisiteContinuation *struct{ SourceRun, Command, Node, Input string }
	}
	if json.Unmarshal(q.Material.Node, &node) != nil || node.PrerequisiteContinuation == nil {
		return false
	}
	p := node.PrerequisiteContinuation
	if p.SourceRun != previous.RunID || q.ContinuationRun != p.SourceRun || p.Command == "" || p.Node == "" || p.Input != "prerequisite" {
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
		Version               uint32
	}
	return json.Unmarshal(next[input], &added) == nil && added.ID != "" && added.ProducerRun != "" && added.Type == "flow.development.implementation" && added.Version == 1
}
