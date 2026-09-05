package flow

import (
	"fmt"
	"time"
)

type NodeState string

const (
	NodePending   NodeState = "pending"
	NodeRunning   NodeState = "running"
	NodeParked    NodeState = "parked"
	NodeSucceeded NodeState = "succeeded"
	NodeFailed    NodeState = "failed"
	NodeSkipped   NodeState = "skipped"
)

type TaskState string

const (
	TaskPending   TaskState = "pending"
	TaskActive    TaskState = "active"
	TaskParked    TaskState = "parked"
	TaskSucceeded TaskState = "succeeded"
	TaskFailed    TaskState = "failed"
	TaskSkipped   TaskState = "skipped"
)

type GoalState string

const (
	GoalActive    GoalState = "active"
	GoalParked    GoalState = "parked"
	GoalSucceeded GoalState = "succeeded"
	GoalFailed    GoalState = "failed"
)

// ArtifactBinding is accepted inline Artifact metadata from the same read snapshot.
// Persistence validates payload/digest; the frontier checks scope, producer and port.
type ArtifactBinding struct {
	ID          string
	Project     ProjectKey
	ProducerRun string
	Type        string
	Version     uint32
}
type NodeSnapshot struct {
	State       NodeState
	AcceptedRun string
	Outcome     string
	Outputs     map[string]ArtifactBinding
	ActiveRun   string
	HasHistory  bool
	retryRun    string
	// RetryNotBefore and Now are elapsed monotonic observations in the same epoch.
	RetryNotBefore time.Duration
}

// DecisionSnapshot contains only the current immutable bundle and its projections.
// The caller owns a consistent read transaction; this evaluator never writes it.
type DecisionSnapshot struct {
	Bundle GoalBundle
	Nodes  map[NodeID]NodeSnapshot
}
type DecisionObservation struct {
	Now              time.Duration
	Capacity         int
	ActiveSlots      int
	QuarantinedSlots int
}
type DecisionReason struct {
	Code       string
	SourceNode NodeID
	SourceTask TaskID
	Edge       Edge
}
type EdgeState string

const (
	EdgeSatisfied  EdgeState = "satisfied"
	EdgeWaiting    EdgeState = "waiting"
	EdgeImpossible EdgeState = "impossible"
)

type EdgeDecision struct {
	State  EdgeState
	Reason DecisionReason
}
type NodeDecision struct {
	Task    TaskID
	Node    NodeID
	State   NodeState
	Ready   bool
	Reasons []DecisionReason
	Inputs  map[string]ArtifactBinding
}
type FrontierDecision struct {
	Nodes map[NodeID]NodeDecision
	Tasks map[TaskID]TaskState
	Goal  GoalState
	Ready []NodeDecision
}
type IntegrityError struct {
	Node   NodeID
	Detail string
}

func (e *IntegrityError) Error() string {
	return fmt.Sprintf("integrity_error at node %s: %s", e.Node, e.Detail)
}
func nodeTerminal(s NodeState) bool { return s == NodeSucceeded || s == NodeFailed || s == NodeSkipped }
func taskTerminal(s TaskState) bool { return s == TaskSucceeded || s == TaskFailed || s == TaskSkipped }
