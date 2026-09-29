package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
)

// NodeRunRequest is Studio's input contract. Bridge maps the consumed Flow
// fields explicitly and preserves fixed graph/input/policy JSON bytes without
// either lifecycle owner importing the other.
type NodeRunRequest struct {
	WorkflowRun, WorkUnit, SessionPurpose, SessionSourceRun string
	FreshRecovery                                           *WorkRecoveryBinding `json:",omitempty"`
	Material                                                *TaskMaterial        `json:",omitempty"`
	InputProjection                                         json.RawMessage      `json:",omitempty"`
	Project                                                 string
	Goal                                                    string
	Task                                                    string
	Node                                                    string
	RunID                                                   string
	Ordinal                                                 int64
	Epoch                                                   int64
	ClaimToken                                              string
	TaskGraph                                               json.RawMessage
	ExecutionGraph                                          json.RawMessage
	ExecutorKey                                             string
	Inputs                                                  json.RawMessage
	Policy                                                  json.RawMessage
	ScopeRevision                                           uint64
	ExecutionPolicy                                         json.RawMessage
	ReplayClass                                             string
	ReplacedRuns                                            []string `json:",omitempty"`
	ContinuationRun                                         string   `json:",omitempty"`
	Checkpoint                                              []byte
	RemainingWork                                           string
	BudgetReference                                         string
}

// CaptureNodeRunRequest validates the Studio-owned projection at the
// Flow-to-Studio boundary and detaches every byte slice from the caller. A
// planning request may omit execution authority, but it must carry the same
// graph, input and task material as a live admission request.
func CaptureNodeRunRequest(request NodeRunRequest) (NodeRunRequest, error) {
	if err := validateCapturedNodeRunRequest(&request); err != nil {
		return NodeRunRequest{}, err
	}
	request.TaskGraph = bytes.Clone(request.TaskGraph)
	request.ExecutionGraph = bytes.Clone(request.ExecutionGraph)
	request.Inputs = bytes.Clone(request.Inputs)
	request.Policy = bytes.Clone(request.Policy)
	request.ExecutionPolicy = bytes.Clone(request.ExecutionPolicy)
	request.ReplacedRuns = slices.Clone(request.ReplacedRuns)
	request.Checkpoint = bytes.Clone(request.Checkpoint)
	if request.FreshRecovery != nil {
		binding := *request.FreshRecovery
		binding.Sources = slices.Clone(binding.Sources)
		for i := range binding.Sources {
			binding.Sources[i].Runs = slices.Clone(binding.Sources[i].Runs)
		}
		request.FreshRecovery = &binding
	}
	request.Material = cloneTaskMaterial(request.Material)
	return request, nil
}

func validateCapturedNodeRunRequest(request *NodeRunRequest) error {
	if request.FreshRecovery != nil && validateFreshRecoveryRequest(request) != nil {
		return ErrConflict
	}
	if !validCapturedNodeRunIdentities(request) {
		return ErrConflict
	}
	if !validCapturedNodeRunAuthority(request) {
		return ErrConflict
	}
	if !validCapturedNodeRunJSON(request) {
		return ErrConflict
	}
	if request.Material == nil {
		return ErrConflict
	}
	return validateTaskMaterial(request)
}

func validCapturedNodeRunIdentities(request *NodeRunRequest) bool {
	for _, identity := range []string{request.Project, request.Goal, request.Task, request.Node, request.ExecutorKey} {
		if !validKey(identity) {
			return false
		}
	}
	optional := append(slices.Clone(request.ReplacedRuns), request.ContinuationRun, request.BudgetReference, request.ReplayClass)
	for _, identity := range optional {
		if identity != "" && !validKey(identity) {
			return false
		}
	}
	return true
}

func validCapturedNodeRunAuthority(request *NodeRunRequest) bool {
	if request.Ordinal < 0 || request.Epoch < 0 {
		return false
	}
	hasAuthority := request.RunID != "" || request.ClaimToken != "" || request.Epoch != 0
	if !hasAuthority {
		return true
	}
	if !validKey(request.RunID) || !validKey(request.ClaimToken) {
		return false
	}
	return request.Epoch != 0
}

func validCapturedNodeRunJSON(request *NodeRunRequest) bool {
	for _, raw := range []json.RawMessage{request.TaskGraph, request.ExecutionGraph, request.Inputs} {
		if !validJSONObject(raw) {
			return false
		}
	}
	for _, raw := range []json.RawMessage{request.Policy, request.ExecutionPolicy} {
		if len(raw) != 0 && !validJSONObject(raw) {
			return false
		}
	}
	return true
}

func validJSONObject(raw json.RawMessage) bool {
	var object map[string]json.RawMessage
	return len(raw) != 0 && json.Unmarshal(raw, &object) == nil && object != nil
}

func cloneTaskMaterial(material *TaskMaterial) *TaskMaterial {
	copyMaterial := *material
	copyMaterial.Node = bytes.Clone(material.Node)
	copyMaterial.Inputs = make(map[string]InputMaterial, len(material.Inputs))
	for port, input := range material.Inputs {
		input.Binding = bytes.Clone(input.Binding)
		input.Payload = bytes.Clone(input.Payload)
		input.Sources = slices.Clone(input.Sources)
		copyMaterial.Inputs[port] = input
	}
	return &copyMaterial
}

// CrewMaterial retains the full canonical Crew material plus the fields needed
// to bind a Lane. Bridge supplies bytes from CrewSnapshot.Material and Digest;
// this validates transport integrity, not the caller's authority to mint config.
type CrewMaterial struct {
	content        string
	digest         [32]byte
	project        string
	agent          string
	contractDigest [32]byte
}

func CaptureCrewMaterial(data []byte, digest [32]byte) (CrewMaterial, error) {
	var out CrewMaterial
	if len(data) == 0 || len(data) > MaxManifestBytes || sha256.Sum256(data) != digest {
		return out, errors.New("invalid Crew material digest or size")
	}
	var binding struct {
		Project        string
		ConfigRevision uint64
		Agent          struct{ ID string }
		Contract       struct{ Digest [32]byte }
	}
	if err := json.Unmarshal(data, &binding); err != nil {
		return out, err
	}
	if !validKey(binding.Project) || !validKey(binding.Agent.ID) || binding.ConfigRevision == 0 || binding.Contract.Digest == ([32]byte{}) {
		return out, errors.New("incomplete Crew material")
	}
	return CrewMaterial{content: string(data), digest: digest, project: binding.Project, agent: binding.Agent.ID, contractDigest: binding.Contract.Digest}, nil
}

func (c CrewMaterial) sameAuthorityExceptRoute(other CrewMaterial) bool {
	if c.project != other.project || c.agent != other.agent || c.contractDigest != other.contractDigest {
		return false
	}
	var before, after map[string]json.RawMessage
	if json.Unmarshal([]byte(c.content), &before) != nil || json.Unmarshal([]byte(other.content), &after) != nil {
		return false
	}
	var oldRoute, newRoute struct{ Role string }
	if json.Unmarshal(before["Route"], &oldRoute) != nil || json.Unmarshal(after["Route"], &newRoute) != nil || oldRoute.Role == "" || oldRoute.Role != newRoute.Role {
		return false
	}
	for _, field := range []string{"ConfigRevision", "ConfigDigest", "Route"} {
		delete(before, field)
		delete(after, field)
	}
	return reflect.DeepEqual(before, after)
}
