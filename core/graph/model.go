// Package graph defines pure goal validation and task lifecycle decisions.
package graph

import "strings"

type Goal struct {
	ID, Title, Spec string
	Summary         string
	SummarySet      bool
	Design          string
	DesignSet       bool
	DesignPublished string
	Issue           int
	PR              int
	LandedCommit    string
	Seq             int
}

type Task struct {
	GoalID, ID, Title, Spec     string
	Status                      Status
	Attempt                     int
	BlockedReason, MergedCommit string
	Touches                     []string
	Brief                       string // Validated JSON; empty means no brief.
	BriefSet                    bool
	Allowed                     []string
	AllowedSet                  bool
	Seq                         int
}

// Edge points from a prerequisite to its dependent task.
type Edge struct {
	GoalID, FromGoal, From, To string
}

// SourceGoal interprets an omitted source as a dependency within the same Goal.
func (e Edge) SourceGoal() string {
	if e.FromGoal == "" {
		return e.GoalID
	}
	return e.FromGoal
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
	ConflictUnresolved  Failure = "conflict_unresolved"
	MergedGateFailed    Failure = "merged_gate_failed"
	MergeRaced          Failure = "merge_raced"
	BudgetExhausted     Failure = "budget_exhausted"
	CompactionFailed    Failure = "compaction_failed"
	NoProgress          Failure = "no_progress"
	ProviderUnavailable Failure = "provider_unavailable"
	ProviderRejected    Failure = "provider_rejected"
	ToolDenied          Failure = "tool_denied"
	NeedsInput          Failure = "needs_input"
	Interrupted         Failure = "interrupted"
	InternalError       Failure = "internal_error"
)

// GoalDisplay distinguishes completed Task work from landing on main.
func GoalDisplay(tasks []Task, landed bool) string {
	status := GoalStatus(tasks)
	if status != "done" {
		return status
	}
	if landed {
		return "landed"
	}
	return "landing"
}

func GoalStatus(tasks []Task) string {
	allDone, allClosed, hasBlocked := true, true, false
	for _, task := range tasks {
		if task.Status == Done {
			continue
		}
		allDone = false
		hasBlocked = hasBlocked || task.Status == Blocked
		allClosed = allClosed && task.Status == Blocked && strings.HasPrefix(task.BlockedReason, "closed: ")
	}
	if allDone {
		return "done"
	}
	if allClosed {
		return "closed"
	}
	if hasBlocked {
		return "blocked"
	}
	return "open"
}
