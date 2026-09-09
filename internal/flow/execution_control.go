package flow

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"reflect"
)

var ErrExecutionControlStale = errors.New("execution_control_stale: query current pause and scope revision")
var ErrExecutionResumeBlocked = errors.New("execution_resume_blocked: scope and execution budget approval required")

// SetExecutionPausedCommand controls new Project admission, not Run cancellation
// or Node recovery. Scope revision is a CAS fence, not a separate pause lifetime:
// replacing a scope never implicitly resumes the Project.
type SetExecutionPausedCommand struct {
	Project               ProjectKey
	CommandID             string
	ExpectedRevision      uint64
	ExpectedScopeRevision uint64
	Paused                bool
	Reason                string
}

type ExecutionControlReceipt struct {
	Project           ProjectKey
	CommandID         string
	Revision          uint64
	ScopeRevision     uint64
	PolicyRevision    uint64
	Paused            bool
	Principal         string
	AuthorityRevision string
	Reason            string
	Digest            [32]byte
}

// SetExecutionPaused accepts trusted operator authority through the same server
// composition contract as execution settings. A resume receipt only removes the
// Project fence; dependency, park, retry, effect and capacity still gate claims
// and invocation admission. It never grants dispatch or replenishes a budget.
func (r Root) SetExecutionPaused(ctx context.Context, caller ExecutionPolicyCaller, c SetExecutionPausedCommand) (ExecutionControlReceipt, error) {
	var out ExecutionControlReceipt
	if err := caller.validate(c.Project); err != nil {
		return out, err
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	if err := validateUTF8Value(reflect.ValueOf(c), "execution_control.command"); err != nil {
		return out, err
	}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	digest := commandDigest("set_execution_paused", struct {
		Principal string
		Command   SetExecutionPausedCommand
	}{caller.Principal, c})
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil || found {
			return err
		}
		if blank(c.Reason) {
			return invalid(InvalidPolicy, "execution_control.reason", "operator reason required")
		}
		current, err := loadExecutionControl(ctx, tx, c.Project)
		if err != nil {
			return err
		}
		scope, err := loadExecutionScope(ctx, tx, c.Project)
		if err != nil {
			return err
		}
		if current.Revision != c.ExpectedRevision || scope.Revision != c.ExpectedScopeRevision || current.Revision >= math.MaxInt64 {
			return ErrExecutionControlStale
		}
		var policyRevision uint64
		if !c.Paused {
			policyRevision, err = validateExecutionResume(ctx, tx, caller, scope)
			if err != nil {
				return err
			}
		}
		out = ExecutionControlReceipt{Project: c.Project, CommandID: c.CommandID, Revision: current.Revision + 1, ScopeRevision: scope.Revision, PolicyRevision: policyRevision, Paused: c.Paused, Principal: caller.Principal, AuthorityRevision: caller.AuthorityRevision, Reason: c.Reason}
		out.Digest = commandDigest("execution_control_snapshot", out)
		if err = persistCommand(ctx, tx, c.Project, c.CommandID, string(c.Project), "", digest, out); err != nil {
			return err
		}
		return persistExecutionControl(ctx, tx, out)
	})
	if err != nil {
		return ExecutionControlReceipt{}, err
	}
	return out, nil
}

// Capacity occupancy and per-Node recovery are waits, not reasons to clear their
// reservations/parks. Only current approval ceilings are checked here; cumulative
// usage and unknown invocation effects remain with the existing budget owner.
func validateExecutionResume(ctx context.Context, tx *sql.Tx, caller ExecutionPolicyCaller, scope ExecutionScopeReceipt) (uint64, error) {
	if scope.Revision == 0 {
		return 0, ErrExecutionResumeBlocked
	}
	policy, err := loadExecutionPolicy(ctx, tx, caller.Project, 0)
	if err != nil {
		return 0, err
	}
	if policy.Revision == 0 {
		return 0, ErrExecutionResumeBlocked
	}
	if err = validateExecutionLimits(policy.Limits, caller.CrewCeiling); err != nil {
		return 0, err
	}
	if err = validateExecutionLimits(policy.Limits, caller.ProjectCeiling); err != nil {
		return 0, err
	}
	for _, value := range policy.Limits.Budget.values() {
		if value != nil && *value == 0 {
			return 0, ErrExecutionResumeBlocked
		}
	}
	return policy.Revision, nil
}

// executionPauseAdmission must be consumed in the transaction creating a new
// Run, never as a cached permission. Claim receipt replay remains historical
// evidence and is deliberately handled before this fence.
func executionPauseAdmission(ctx context.Context, tx *sql.Tx, project ProjectKey) (string, error) {
	control, err := loadExecutionControl(ctx, tx, project)
	if err != nil {
		return "", err
	}
	if control.Paused {
		return "execution_paused", nil
	}
	return "", nil
}
