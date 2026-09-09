package studio

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
)

// NodeRunRequest is Studio's input contract. Bridge converts the Flow request
// through JSON, preserving fixed graph/input/policy bytes without importing a
// sibling lifecycle owner. It is supplied only after claim authentication.
type NodeRunRequest struct {
	Material        *TaskMaterial   `json:",omitempty"`
	InputProjection json.RawMessage `json:",omitempty"`
	Project         string
	Goal            string
	Task            string
	Node            string
	RunID           string
	Ordinal         int64
	Epoch           int64
	ClaimToken      string
	TaskGraph       json.RawMessage
	ExecutionGraph  json.RawMessage
	ExecutorKey     string
	Inputs          json.RawMessage
	Policy          json.RawMessage
	ScopeRevision   uint64
	ExecutionPolicy json.RawMessage
	ReplayClass     string
	ReplacedRuns    []string `json:",omitempty"`
	ContinuationRun string   `json:",omitempty"`
	Checkpoint      []byte
	RemainingWork   string
	BudgetReference string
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
