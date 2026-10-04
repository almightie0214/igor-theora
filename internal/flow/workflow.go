package flow

import "errors"

var ErrWorkflowHistory = errors.New("workflow_history_requires_explicit_fresh_start")
var ErrWorkUnit = errors.New("invalid_work_unit")

// WorkflowRun owns Task progress through registered work and accepted results.
type WorkflowRun struct {
	StartCommit        string
	ID                 string
	Project            ProjectKey
	Goal               GoalID
	Task               TaskID
	PreviousCheckpoint string
	LastCheckpoint     string
	Reason             string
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
	WorkUnit           WorkID
	Outcome            string
	SourceExecution    string
	PreviousCheckpoint string
	CompletionEvidence
}

type RegisterWorkUnitCommand struct {
	Project      ProjectKey
	CommandID    string
	RunID        string
	Epoch        int64
	ClaimToken   string
	Unit         WorkUnit
	Requirements []WorkDependency
	Required     bool
}

type CompleteWorkUnitCommand struct {
	Project    ProjectKey
	CommandID  string
	RunID      string
	Epoch      int64
	ClaimToken string
	WorkUnit   WorkID
	Result     *SettleCommand
	Outcome    string
	CompletionEvidence
}
