package graph

import (
	"errors"
	"fmt"
	"strings"
)

type EventKind string

const (
	DependenciesDone       EventKind = "dependencies_done"
	AttemptStarted         EventKind = "attempt_started"
	AttemptFailed          EventKind = "attempt_failed"
	AttemptSplit           EventKind = "attempt_split"
	AttemptContinued       EventKind = "attempt_continued"
	AttemptAdviceRequested EventKind = "attempt_advice_requested"
	AttemptMerged          EventKind = "attempt_merged"
	ReviewPassed           EventKind = "review_passed"
	Reset                  EventKind = "reset"
	Retry                  EventKind = "retry"
	Answer                 EventKind = "answer"
	BudgetGrant            EventKind = "budget_grant"
	Close                  EventKind = "close"
	UserStopped            EventKind = "user_stopped"
	ExecutionStarted       EventKind = "execution_started"
	AnswerWaitExpired      EventKind = "answer_wait_expired"
)

type Event struct {
	Kind                EventKind
	Failure             Failure
	Commit, Question    string
	Reason              string
	MaxAttempts         int
	AllDependenciesDone bool
	LimitReached        bool
	GoalReviewRunning   bool
}

type Transition struct {
	From, To                     Status
	Reason                       string
	Failure                      Failure
	Attempt                      int
	MergedCommit                 string
	PauseReason, FromPauseReason string
}

var ErrTransitionNotAllowed = errors.New("task transition not allowed")

type EventError struct{ Rule string }

func (e *EventError) Error() string { return "invalid task event: " + e.Rule }

// Callers confirm scheduler slots and merge refs; this package has no external effects.
func Next(task Task, ev Event) (Transition, error) {
	switch ev.Kind {
	case UserStopped, ExecutionStarted, AnswerWaitExpired:
		return executionTransition(task, ev)
	case Close:
		return closeTask(task, ev)
	case AttemptAdviceRequested:
		return requestAttemptAdvice(task, ev)
	case Answer:
		if task.Status == Paused {
			return executionTransition(task, ev)
		}
	}
	if ev.Kind == ReviewPassed {
		if err := validateReviewPass(task, ev); err != nil {
			return Transition{}, err
		}
	}
	from, to := eventStates(task, ev.Kind)
	if task.Status != from || from == "" {
		return Transition{}, fmt.Errorf("%w: %s -> %s (%s)", ErrTransitionNotAllowed, task.Status, to, ev.Kind)
	}
	if err := validateEvent(task, ev); err != nil {
		return Transition{}, err
	}
	return taskEventTransition(task, to, ev)
}

func taskEventTransition(task Task, to Status, ev Event) (Transition, error) {
	tr := Transition{From: task.Status, To: to, Attempt: task.Attempt, FromPauseReason: task.PauseReason}
	switch ev.Kind {
	case AttemptStarted:
		if tr.Attempt == 0 {
			tr.Attempt = 1
		}
	case AttemptContinued:
		if tr.Attempt == int(^uint(0)>>1) {
			return Transition{}, &EventError{"attempt_overflow"}
		}
		tr.Attempt++
	case AttemptMerged, ReviewPassed:
		tr.MergedCommit = ev.Commit
	case AttemptFailed:
		return failedAttempt(tr, ev)
	case Reset:
		tr.Failure = Interrupted
	case Retry:
		tr.Attempt = 0
		if !ev.AllDependenciesDone {
			tr.To = Pending
		}
	}
	return tr, nil
}

// Selection alone is not dispatch, so it must not change lifecycle state.
func executionTransition(task Task, ev Event) (Transition, error) {
	tr := Transition{From: task.Status, Attempt: task.Attempt, FromPauseReason: task.PauseReason}
	if task.Attempt < 0 {
		return Transition{}, &EventError{"negative_attempt"}
	}
	background := task.ID == "goal-review" && task.Compare == "" && task.Attempt == 0
	switch ev.Kind {
	case UserStopped, AnswerWaitExpired:
		return pauseTask(task, ev)
	case Answer:
		if task.PauseReason != AnswerWait || task.Attempt == 0 {
			break
		}
		fallthrough
	case ExecutionStarted:
		if task.Status == Paused && ev.AllDependenciesDone {
			if background {
				tr.To = ReadyStatus
				return tr, nil
			}
			if task.Attempt > 0 {
				tr.To = Running
				return tr, nil
			}
		}
	}
	return Transition{}, fmt.Errorf("%w: %s (%s)", ErrTransitionNotAllowed, task.Status, ev.Kind)
}

func pauseTask(task Task, ev Event) (Transition, error) {
	running := task.Status == Running && task.Attempt > 0
	background := task.ID == "goal-review" && task.Compare == "" && task.Attempt == 0 && task.Status == ReadyStatus && ev.GoalReviewRunning
	waiting := task.Status == Paused && task.PauseReason == AnswerWait
	reason := AnswerWait
	allowed := running
	if ev.Kind == UserStopped {
		reason, allowed = UserStop, running || background || waiting
	}
	if !allowed {
		return Transition{}, fmt.Errorf("%w: %s (%s)", ErrTransitionNotAllowed, task.Status, ev.Kind)
	}
	return Transition{From: task.Status, To: Paused, Attempt: task.Attempt, Failure: Interrupted, PauseReason: reason, FromPauseReason: task.PauseReason}, nil
}

func closeTask(task Task, ev Event) (Transition, error) {
	switch task.Status {
	case Pending, ReadyStatus, Blocked, Paused:
		if err := validateEvent(task, ev); err != nil {
			return Transition{}, err
		}
		return Transition{From: task.Status, To: Blocked, Attempt: task.Attempt, Reason: "closed: " + ev.Reason, FromPauseReason: task.PauseReason}, nil
	default:
		return Transition{}, fmt.Errorf("%w: %s -> %s (%s)", ErrTransitionNotAllowed, task.Status, Blocked, ev.Kind)
	}
}

func requestAttemptAdvice(task Task, ev Event) (Transition, error) {
	if task.Status != Blocked {
		return Transition{}, fmt.Errorf("%w: %s -> ready (%s)", ErrTransitionNotAllowed, task.Status, ev.Kind)
	}
	if task.Attempt <= 0 || !ConsumesAttempt(Failure(task.BlockedReason), false) {
		return Transition{}, &EventError{"invalid_advice_entry"}
	}
	tr := Transition{From: Blocked, To: ReadyStatus, Attempt: task.Attempt}
	if !ev.AllDependenciesDone {
		tr.To = Pending
	}
	return tr, nil
}

func eventStates(task Task, kind EventKind) (Status, Status) {
	switch kind {
	case DependenciesDone:
		return Pending, ReadyStatus
	case AttemptStarted:
		return ReadyStatus, Running
	case AttemptFailed, AttemptContinued, Reset:
		return Running, ReadyStatus
	case AttemptSplit:
		return Running, Pending
	case ReviewPassed:
		if task.Compare != "" {
			return Running, Done
		}
		return ReadyStatus, Done
	case AttemptMerged:
		return Running, Done
	case Retry, Answer, BudgetGrant:
		return Blocked, ReadyStatus
	default:
		return "", ""
	}
}

func actionBlockReason(kind EventKind, reason string) bool {
	if kind == BudgetGrant {
		return strings.HasPrefix(reason, "budget_exhausted: ") || strings.HasPrefix(reason, "line_budget: ")
	}
	return strings.HasPrefix(reason, "needs_input: ")
}

func validateReviewPass(task Task, ev Event) error {
	if (task.ID != "goal-review" && task.Compare == "") || strings.TrimSpace(ev.Commit) == "" {
		return &EventError{"invalid_goal_review_pass"}
	}
	return nil
}

func validateTaskAttempt(task Task) error {
	if task.Attempt < 0 {
		return &EventError{"negative_attempt"}
	}
	if task.Status == Running && task.Attempt == 0 {
		return &EventError{"running_without_attempt"}
	}
	return nil
}

func validateEvent(task Task, ev Event) error {
	if err := validateTaskAttempt(task); err != nil {
		return err
	}
	switch ev.Kind {
	case Close:
		if strings.TrimSpace(ev.Reason) == "" {
			return &EventError{"missing_close_reason"}
		}
	case DependenciesDone:
		if !ev.AllDependenciesDone {
			return fmt.Errorf("%w: %s -> %s (dependencies incomplete)", ErrTransitionNotAllowed, task.Status, ReadyStatus)
		}
	case ReviewPassed:
		return validateReviewPass(task, ev)
	case AttemptMerged:
		if strings.TrimSpace(ev.Commit) == "" {
			return &EventError{"missing_merged_commit"}
		}
	case AttemptSplit:
		if task.Compare != "" {
			return &EventError{"compare_split"}
		}
	case AttemptFailed:
		if ev.MaxAttempts < 1 {
			return &EventError{"invalid_max_attempts"}
		}
	case BudgetGrant, Answer:
		prefix := map[EventKind]string{BudgetGrant: "budget_exhausted: ", Answer: "needs_input: "}[ev.Kind]
		if !actionBlockReason(ev.Kind, task.BlockedReason) {
			return fmt.Errorf("%w: %s requires %s blocked", ErrTransitionNotAllowed, ev.Kind, prefix)
		}
	}
	return nil
}

// ConsumesAttempt classifies failures independently of the stage that ended.
// A valid same-attempt continuation is checked by the execution owner first.
func ConsumesAttempt(failure Failure, limitReached bool) bool {
	if failure == BudgetExhausted && limitReached {
		return false
	}
	switch failure {
	case NoSubmit, EmptyCandidate, GateFailed, ReviewRejected, MergeConflict, MergedGateFailed, MergeRaced, BudgetExhausted, CompactionFailed, NoProgress, ToolDenied, InternalError:
		return true
	default:
		return false
	}
}

func failedAttempt(tr Transition, ev Event) (Transition, error) {
	tr.Failure = ev.Failure
	if ConsumesAttempt(ev.Failure, ev.LimitReached) {
		if tr.Attempt >= ev.MaxAttempts {
			tr.To, tr.Reason = Blocked, string(ev.Failure)
		} else {
			tr.Attempt++
		}
		return tr, nil
	}
	if ev.Failure == LineBudgetExceeded {
		tr.To, tr.Reason = Blocked, "line_budget: "+ev.Reason
		return tr, nil
	}
	if ev.Failure == BudgetExhausted && ev.LimitReached {
		tr.To, tr.Reason = Blocked, "budget_exhausted: "+ev.Reason
		return tr, nil
	}
	switch ev.Failure {
	case Interrupted, ProviderUnavailable, ProviderRejected, ConflictUnresolved:
		return tr, nil
	case NeedsInput:
		if strings.TrimSpace(ev.Question) == "" {
			return Transition{}, &EventError{"missing_question"}
		}
		tr.To, tr.Reason = Blocked, "needs_input: "+ev.Question
		return tr, nil
	default:
		return Transition{}, &EventError{"unknown_failure"}
	}
}
