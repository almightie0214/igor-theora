package flow

import "time"

// IDs are opaque identities, not user keys or timestamp-derived ordering.
type (
	ProjectKey string
	GoalID     string
	TaskID     string
	GraphID    string
	WorkID     string
	GoalKey    string
	TaskKey    string
	WorkKey    string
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
	AuthoringOrigin *AuthoringOrigin `json:",omitempty"`
	Description     string           `json:",omitempty"`
	Project         ProjectKey
	ID              GoalID
	Key             GoalKey
	Objective       string
	Graph           GraphRevision
	Tasks           []Task
	Edges           []TaskEdge
}

// AuthoringOrigin identifies the immutable, approved registration source. It is
// provenance only, never Task execution authority or a copy of private input.
type AuthoringOrigin struct {
	Case     string
	Revision uint64
	Digest   [32]byte
	Decision string
}

type Task struct {
	Description string `json:",omitempty"`
	ID          TaskID
	Key         TaskKey
	Objective   string
	Priority    int
	Workflow    WorkflowSpecification
}

type WorkflowSpecification struct {
	StartCommit  string `json:",omitempty"`
	WorkflowRun  string
	Units        []WorkUnit
	Requirements []WorkDependency
	Required     []WorkID
	Development  *DevelopmentWorkflowTemplate `json:",omitempty"`
}

type WorkUnit struct {
	// MainIntegration is owner-installed on a fresh attempt after a protected branch refusal.
	MainIntegration           bool   `json:",omitempty"`
	AuthoredWork              WorkID `json:",omitempty"`
	WorkflowRun               string
	Parent                    WorkID
	SourceWork                WorkID
	Meaning                   string
	SessionPurpose            string
	ContextKey                string
	Work                      WorkContract
	InvestigationContinuation *InvestigationContinuation `json:",omitempty"`
	Investigation             *InvestigationMaterial     `json:",omitempty"`
	PrerequisiteWork          *PrerequisiteDesign        `json:",omitempty"`
	PrerequisiteContinuation  *PrerequisiteContinuation  `json:",omitempty"`
	ReviewTriage              *ReviewTriageMaterial      `json:",omitempty"`
	ID                        WorkID
	Key                       WorkKey
	ExecutorKey               string
	Outcomes                  []string
	Inputs                    []Port
	Outputs                   []Port
	// A pointer distinguishes an omitted policy from explicit zero retries.
	Policy *RetryPolicy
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

// RetryPolicy budgets retries between executions, not Agent Steps.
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
// WorkDependency encoding belongs to the single current Graph contract.
type WorkDependency struct {
	From    WorkID
	To      WorkID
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
