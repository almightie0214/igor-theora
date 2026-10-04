package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
)

// WorkExecutionRequest is Studio's input contract. Bridge maps the consumed Flow
// fields explicitly and preserves fixed graph/input/policy JSON bytes without
// either lifecycle owner importing the other.
type WorkExecutionRequest struct {
	StartCommit                                               string                  `json:",omitempty"`
	PreservedSource                                           *PreservedSourceBinding `json:",omitempty"`
	WorkflowRun, WorkUnit, SessionPurpose, ContextKey         string
	ContextSourceRun, WorkspaceSourceRun, AccountingSourceRun string
	SelectedSession, SelectionCommand, SessionPreparation     string
	SelectionRevision                                         uint64
	SessionHandoffDigest                                      [32]byte
	FreshRecovery                                             *WorkRecoveryBinding        `json:",omitempty"`
	SubmissionRecovery                                        *SubmissionRecoveryEvidence `json:",omitempty"`
	Material                                                  *TaskMaterial               `json:",omitempty"`
	InputProjection                                           json.RawMessage             `json:",omitempty"`
	Project                                                   string
	Goal                                                      string
	Task                                                      string

	RunID           string
	Epoch           int64
	ClaimToken      string
	TaskGraph       json.RawMessage
	ExecutorKey     string
	Inputs          json.RawMessage
	Policy          json.RawMessage
	ScopeRevision   uint64
	ReplayClass     string
	ReplacedRuns    []string `json:",omitempty"`
	ContinuationRun string   `json:",omitempty"`
	Checkpoint      []byte
	RemainingWork   string
	BudgetReference string
}

// CaptureWorkExecutionRequest validates the Studio-owned projection at the
// Flow-to-Studio boundary and detaches every byte slice from the caller. A
// planning request may omit execution authority, but it must carry the same
// graph, input and task material as a live admission request.
func CaptureWorkExecutionRequest(request WorkExecutionRequest) (WorkExecutionRequest, error) {
	if err := validateCapturedWorkExecutionRequest(&request); err != nil {
		return WorkExecutionRequest{}, err
	}
	request.TaskGraph = bytes.Clone(request.TaskGraph)
	request.Inputs = bytes.Clone(request.Inputs)
	request.Policy = bytes.Clone(request.Policy)
	request.ReplacedRuns = slices.Clone(request.ReplacedRuns)
	request.Checkpoint = bytes.Clone(request.Checkpoint)
	if request.PreservedSource != nil {
		request.PreservedSource = new(*request.PreservedSource)
	}
	if request.SubmissionRecovery != nil {
		request.SubmissionRecovery = new(*request.SubmissionRecovery)
	}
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

func validateCapturedWorkExecutionRequest(request *WorkExecutionRequest) error {
	if request.SubmissionRecovery != nil && !validSubmissionRecoveryRequest(request) {
		return ErrConflict
	}
	if request.PreservedSource != nil && !validCapturedPreservedSource(request.PreservedSource) {
		return ErrConflict
	}
	if request.FreshRecovery != nil && validateFreshRecoveryRequest(request) != nil {
		return ErrConflict
	}
	if !validCapturedWorkExecutionIdentities(request) {
		return ErrConflict
	}
	if !validCapturedWorkExecutionAuthority(request) {
		return ErrConflict
	}
	if !validCapturedWorkExecutionJSON(request) {
		return ErrConflict
	}
	if request.Material == nil {
		return ErrConflict
	}
	return validateTaskMaterial(request)
}

func validCapturedPreservedSource(p *PreservedSourceBinding) bool {
	return validKey(p.Source) && validKey(p.SourceWorkflow) && validKey(p.AccountingIdentity) && (p.WorkspaceExecution == "" || validKey(p.WorkspaceExecution)) && (p.AccountingContext == "" || validIdentityText(p.AccountingContext)) && p.SealDigest != ([32]byte{}) && p.AccountingDigest != ([32]byte{}) && p.ConnectionDigest != ([32]byte{})
}

func validCapturedWorkExecutionIdentities(request *WorkExecutionRequest) bool {
	if request.ContextKey != "" && !validIdentityText(request.ContextKey) {
		return false
	}
	for _, identity := range []string{request.Project, request.Goal, request.Task, request.WorkflowRun, request.ExecutorKey} {
		if !validKey(identity) {
			return false
		}
	}
	optional := append(slices.Clone(request.ReplacedRuns), request.ContinuationRun, request.BudgetReference, request.ReplayClass, request.ContextSourceRun, request.WorkspaceSourceRun, request.AccountingSourceRun, request.SelectedSession, request.SelectionCommand, request.SessionPreparation)
	for _, identity := range optional {
		if identity != "" && !validKey(identity) {
			return false
		}
	}
	return true
}

func validCapturedWorkExecutionAuthority(request *WorkExecutionRequest) bool {
	if request.Epoch < 0 {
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

func validCapturedWorkExecutionJSON(request *WorkExecutionRequest) bool {
	for _, raw := range []json.RawMessage{request.TaskGraph, request.Inputs} {
		if !validJSONObject(raw) {
			return false
		}
	}
	for _, raw := range []json.RawMessage{request.Policy} {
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
	copyMaterial.WorkUnit = bytes.Clone(material.WorkUnit)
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
