package flow

import "time"

// IDs are opaque identities, not user keys or timestamp-derived ordering.
type (
	ProjectKey string
	GoalID     string
	TaskID     string
	GraphID    string
	NodeID     string
	GoalKey    string
	TaskKey    string
	NodeKey    string
)

// GraphRevision identifies an immutable definition. ContentDigest is populated
// by the publish boundary from canonical content, never trusted as validation.
type GraphRevision struct {
	ID       GraphID
	Revision uint64

	ContentDigest [32]byte
}

// GoalBundle is a static publish candidate, not a mutable runtime projection.
// Validation borrows this data read-only; the publish owner must snapshot it.
type GoalBundle struct {
	Description string `json:",omitempty"`
	Project     ProjectKey
	ID          GoalID
	Key         GoalKey
	Objective   string
	Graph       GraphRevision
	Tasks       []Task
	Edges       []TaskEdge
}

type Task struct {
	Description string `json:",omitempty"`
	ID          TaskID
	Key         TaskKey
	Objective   string
	Priority    int
	Graph       ExecutionGraph
}

type ExecutionGraph struct {
	Revision        GraphRevision
	Nodes           []Node
	Edges           []Edge
	CompletionNodes []NodeID
	Development     *DevelopmentGraphTemplate `json:",omitempty"`
}

type Node struct {
	InvestigationContinuation *InvestigationContinuation    `json:",omitempty"`
	Investigation             *InvestigationMaterial        `json:",omitempty"`
	PrerequisiteAnalysis      *PrerequisiteAnalysisMaterial `json:",omitempty"`
	PrerequisiteWork          *PrerequisiteDesign           `json:",omitempty"`
	PrerequisiteContinuation  *PrerequisiteContinuation     `json:",omitempty"`
	ReviewTriage              *ReviewTriageMaterial         `json:",omitempty"`
	ID                        NodeID
	Key                       NodeKey
	ExecutorKey               string
	Outcomes                  []string
	Inputs                    []Port
	Outputs                   []Port
	// A pointer distinguishes an omitted policy from explicit zero retries.
	Policy *RetryPolicy
	// ConflictAnalysis is Flow-authenticated read context, not Tool authority.
	ConflictAnalysis *ConflictAnalysisMaterial `json:",omitempty"`
	// ConflictRepair seals source and assignment fences; it is not a ReviewVerdict.
	ConflictRepair *ConflictRepairMaterial `json:",omitempty"`
}

// Port is required and single-bound. Optional/default/multi-producer inputs
// have no representation in this contract.
type Port struct {
	Name string
	Type string
}

type ExhaustionAction string

const (
	ExhaustedPark ExhaustionAction = "park"
	ExhaustedFail ExhaustionAction = "fail"
)

// RetryPolicy budgets retries between NodeRuns, not Agent Steps.
type RetryPolicy struct {
	Revision    uint64
	MaxRetries  int
	RetryDelay  time.Duration
	OnExhausted ExhaustionAction
}

type EdgeKind string

const (
	RequiresSuccess  EdgeKind = "requires_success"
	RequiresTerminal EdgeKind = "requires_terminal"
	OrdersAfter      EdgeKind = "orders_after"
	OnOutcome        EdgeKind = "on_outcome"
	Consumes         EdgeKind = "consumes"
)

// All incoming edges are AND gates. OR joins and dynamic patches are unsupported.
// Edge encoding belongs to the single current Graph contract.
type Edge struct {
	From    NodeID
	To      NodeID
	Kind    EdgeKind
	Outcome string
	Output  string
	Input   string
}

type TaskEdge struct {
	From TaskID
	To   TaskID
	Kind EdgeKind
}
