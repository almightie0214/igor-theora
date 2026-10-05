// Package graph defines pure goal validation and task lifecycle decisions.
package graph

type Goal struct {
	ID, Title, Spec string
}

type Task struct {
	GoalID, ID, Title, Spec     string
	Status                      Status
	Attempt                     int
	BlockedReason, MergedCommit string
	Touches                     []string
}

// Edge points from a prerequisite to its dependent task within one goal.
type Edge struct {
	GoalID, From, To string
}

type TaskRef struct {
	GoalID, ID string
	Touches    []string
}

type taskKey struct{ goal, id string }

type Status string

const (
	Pending     Status = "pending"
	ReadyStatus Status = "ready"
	Running     Status = "running"
	Done        Status = "done"
	Blocked     Status = "blocked"
)

type Failure string

const (
	NoSubmit            Failure = "no_submit"
	EmptyCandidate      Failure = "empty_candidate"
	GateFailed          Failure = "gate_failed"
	ReviewRejected      Failure = "review_rejected"
	MergeConflict       Failure = "merge_conflict"
	MergedGateFailed    Failure = "merged_gate_failed"
	MergeRaced          Failure = "merge_raced"
	BudgetExhausted     Failure = "budget_exhausted"
	NoProgress          Failure = "no_progress"
	ProviderUnavailable Failure = "provider_unavailable"
	ProviderRejected    Failure = "provider_rejected"
	ToolDenied          Failure = "tool_denied"
	NeedsInput          Failure = "needs_input"
	Interrupted         Failure = "interrupted"
	InternalError       Failure = "internal_error"
)

func GoalStatus(tasks []Task) string {
	allDone := true
	for _, task := range tasks {
		if task.Status == Blocked {
			return "blocked"
		}
		allDone = allDone && task.Status == Done
	}
	if allDone {
		return "done"
	}
	return "open"
}
