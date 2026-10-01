package bridge

import (
	"context"
	"database/sql"
	"errors"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type executionStartRecoveryError struct {
	failure flow.ExecutionStartFailure
	cause   error
}

func (e *executionStartRecoveryError) Error() string {
	return e.failure.ChildCall + ": " + e.failure.ErrorKind
}
func (e *executionStartRecoveryError) Unwrap() error { return e.cause }

func executionStartChildFailure(call, owner string, cause error) error {
	kind := "owner_rejected"
	switch {
	case errors.Is(cause, flow.ErrTaskCompletionAnalysisActive):
		kind = "analysis_active"
	case errors.Is(cause, flow.ErrDevelopmentExpansion):
		kind = "development_expansion"
	case errors.Is(cause, flow.ErrNotFound), errors.Is(cause, sql.ErrNoRows):
		kind = "not_found"
	case errors.Is(cause, flow.ErrRevisionConflict), errors.Is(cause, crew.ErrRevisionConflict):
		kind = "revision_conflict"
	case errors.Is(cause, flow.ErrExecutionStartStale), errors.Is(cause, flow.ErrStaleRun):
		kind = "stale_authority"
	case errors.Is(cause, flow.ErrExecutionResumeBlocked):
		kind = "resume_blocked"
	case errors.Is(cause, flow.ErrResumeDenied):
		kind = "resume_denied"
	case errors.Is(cause, studio.ErrConflict):
		kind = "studio_conflict"
	case errors.Is(cause, context.Canceled):
		kind = "cancelled"
	case errors.Is(cause, context.DeadlineExceeded):
		kind = "deadline_exceeded"
	}
	return &executionStartRecoveryError{flow.ExecutionStartFailure{ChildCall: call, Owner: owner, ErrorKind: kind}, cause}
}
