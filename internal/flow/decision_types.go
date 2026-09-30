package flow

import (
	"fmt"
	"time"
)

type WorkState string

const (
	WorkPending   WorkState = "pending"
	WorkRunning   WorkState = "running"
	WorkParked    WorkState = "parked"
	WorkSucceeded WorkState = "succeeded"
	WorkFailed    WorkState = "failed"
	WorkSkipped   WorkState = "skipped"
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
}
type WorkSnapshot struct {
	HoldReason      string `json:",omitempty"`
	ExclusionSource WorkID `json:",omitempty"`
	State           WorkState
	AcceptedRun     string
	Outcome         string
	Outputs         map[string]ArtifactBinding
	ActiveRun       string
	HasHistory      bool
	retryRun        string
	// RetryNotBefore and Now are elapsed monotonic observations in the same epoch.
	RetryNotBefore time.Duration
}

// DecisionSnapshot contains only the current immutable bundle and its projections.
// The caller owns a consistent read transaction; this evaluator never writes it.
type DecisionSnapshot struct {
	Bundle GoalBundle
	Units  map[WorkID]WorkSnapshot
}
type DecisionObservation struct {
	Now time.Duration
}
type DecisionReason struct {
	Code           string
	SourceWork     WorkID
	SourceTask     TaskID
	WorkDependency WorkDependency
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
type WorkDecision struct {
	ExclusionSource WorkID `json:",omitempty"`
	Task            TaskID
	WorkUnit        WorkID
	State           WorkState
	Ready           bool
	Reasons         []DecisionReason
	Inputs          map[string]ArtifactBinding
}
type FrontierDecision struct {
	Units map[WorkID]WorkDecision
	Tasks map[TaskID]TaskState
	Goal  GoalState
	Ready []WorkDecision
}
type IntegrityError struct {
	WorkUnit WorkID
	Detail   string
}

func (e *IntegrityError) Error() string {
	return fmt.Sprintf("integrity_error at node %s: %s", e.WorkUnit, e.Detail)
}
func nodeTerminal(s WorkState) bool { return s == WorkSucceeded || s == WorkFailed || s == WorkSkipped }
func taskTerminal(s TaskState) bool { return s == TaskSucceeded || s == TaskFailed || s == TaskSkipped }
