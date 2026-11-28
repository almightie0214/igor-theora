package graph

import "strings"

type Goal struct {
	ID, Title, Spec string
	Summary         string
	DefectOf        string
	RelatedGoals    []string
	SummarySet      bool
	Design          string
	DesignSet       bool
	Issue           int
	Seq             int
	Priority        int
	Stopped         bool
	Compare         bool
}

type Task struct {
	GoalID, ID, Title, Spec     string
	Status                      Status
	PauseReason                 string
	Attempt                     int
	BlockedReason, MergedCommit string
	Touches                     []string
	Claims                      []string
	ClaimRestart                bool
	Brief                       string
	BriefSet                    bool
	Allowed                     []string
	AllowedSet                  bool
	Checks                      [][]string
	ChecksRaw                   string
	Seq                         int
	Compare                     string
	Reverts                     string
	GoalReview                  bool
}

type Edge struct {
	GoalID, FromGoal, From, To string
	FromReview                 bool
}

func (e Edge) SourceGoal() string {
	if e.FromGoal == "" {
		return e.GoalID
	}
	return e.FromGoal
}

type TaskRef struct {
	GoalID, ID string
	Touches    []string
	Isolated   bool
	Pair       string
	GoalReview bool
}

type taskKey struct{ goal, id string }

type Status string

const (
	Pending     Status = "pending"
	ReadyStatus Status = "ready"
	Running     Status = "running"
	Done        Status = "done"
	Blocked     Status = "blocked"
	Paused      Status = "paused"
)

const (
	UserStop   = "user_stop"
	AnswerWait = "answer_wait"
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
	ContextOverflow     Failure = "context_overflow"
	CompactionFailed    Failure = "compaction_failed"
	NoProgress          Failure = "no_progress"
	ProviderUnavailable Failure = "provider_unavailable"
	ProviderRejected    Failure = "provider_rejected"
	ToolDenied          Failure = "tool_denied"
	Interrupted         Failure = "interrupted"
	StoppedCheck        Failure = "stopped_check" // A stage run ended by a human stop; the attempt is kept.
	InternalError       Failure = "internal_error"
)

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
