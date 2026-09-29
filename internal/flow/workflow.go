package flow

import "errors"

var ErrWorkflowHistory = errors.New("workflow_history_requires_explicit_fresh_start")
var ErrWorkUnit = errors.New("invalid_work_unit")

// WorkflowRun is the identity of a Task execution, not a second lifecycle.
// Node projections remain the sole authority for scheduling and Task completion.
type WorkflowRun struct {
	ID                 string
	Project            ProjectKey
	Goal               GoalID
	Task               TaskID
	Graph              GraphID
	StartedRevision    uint64
	PreviousCheckpoint string
	LastCheckpoint     string
	Reason             string
}

// WorkUnit records a declared completion boundary. Non-node subunits do not
// participate in graph scheduling and cannot imply parent or Task success.
type WorkUnit struct {
	ID             string
	WorkflowRun    string
	Parent         string
	Node           NodeID
	Meaning        string
	SessionPurpose string
}

// CompletionEvidence contains Studio-owned immutable preservation/evidence
// references. Deterministic work may have no Session; code evidence always
// identifies both the exact commit and tree before Flow accepts completion.
type CompletionEvidence struct {
	Session        string
	LedgerRevision int64
	Commit         string
	Tree           string
	Evidence       []string
}

type CompletionCheckpoint struct {
	ID                 string
	WorkflowRun        string
	WorkUnit           string
	Outcome            string
	SourceAttempt      string
	PreviousCheckpoint string
	CompletionEvidence
}

type RegisterWorkUnitCommand struct {
	Project    ProjectKey
	CommandID  string
	RunID      string
	Epoch      int64
	ClaimToken string
	Unit       WorkUnit
}

type CompleteWorkUnitCommand struct {
	Project    ProjectKey
	CommandID  string
	RunID      string
	Epoch      int64
	ClaimToken string
	WorkUnit   string
	Outcome    string
	CompletionEvidence
}
