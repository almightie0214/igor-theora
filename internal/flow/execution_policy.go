package flow

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"reflect"
)

var ErrExecutionPolicyAuthority = errors.New("execution_policy_authority_required")
var ErrExecutionPolicyStale = errors.New("execution_policy_stale: query current revision")

// ExecutionBudget defines new admission ceilings, not a balance or a refill.
// Nil is explicitly unbounded (including MaxSteps); a pointer to zero denies
// consumption. Composition maps these ceilings to Studio's metered snapshot,
// preserving provenance and its cumulative accounting/unknown-effect fences.
type ExecutionBudget struct {
	MaxSteps         *uint64
	InputTokens      *uint64
	OutputTokens     *uint64
	ReasoningTokens  *uint64
	CostMicros       *uint64
	WallMilliseconds *uint64
}

type ExecutionLimits struct {
	Concurrency int
	Budget      ExecutionBudget
}

// ExecutionPolicyCaller comes from authenticated server composition, never from
// the command payload or an agent declaration. Both ceilings are resolved from
// current trusted Crew/Project configuration; missing authority fails closed.
type ExecutionPolicyCaller struct {
	Project           ProjectKey
	Principal         string
	Operator          bool
	AuthorityRevision string
	CrewCeiling       ExecutionLimits
	ProjectCeiling    ExecutionLimits
}

type UpdateExecutionPolicyCommand struct {
	Project          ProjectKey
	CommandID        string
	ExpectedRevision uint64
	Limits           ExecutionLimits
	Reason           string
}

// ExecutionPolicyReceipt is immutable. Revision zero means unapproved, never
// unlimited. Settings do not approve resume, reset usage, or release reservations.
type ExecutionPolicyReceipt struct {
	Project           ProjectKey
	CommandID         string
	Revision          uint64
	Principal         string
	AuthorityRevision string
	CrewCeiling       ExecutionLimits
	ProjectCeiling    ExecutionLimits
	Limits            ExecutionLimits
	Reason            string
	Digest            [32]byte
}

func (a ExecutionPolicyCaller) validate(project ProjectKey) error {
	if !a.Operator || a.Project != project || blank(a.Principal) || blank(a.AuthorityRevision) {
		return ErrExecutionPolicyAuthority
	}
	if err := validateUTF8Value(reflect.ValueOf(a), "execution_policy.caller"); err != nil {
		return err
	}
	return validateCommandIdentity(project, a.Principal)
}

func validateExecutionLimits(limits, ceiling ExecutionLimits) error {
	if limits.Concurrency <= 0 || ceiling.Concurrency <= 0 || limits.Concurrency > ceiling.Concurrency {
		return invalid(InvalidPolicy, "execution_policy.concurrency", "positive concurrency within authority ceiling required")
	}
	requested, maximum := limits.Budget.values(), ceiling.Budget.values()
	for i, bound := range maximum {
		if bound != nil && (requested[i] == nil || *requested[i] > *bound) {
			return invalid(InvalidPolicy, "execution_policy.budget", "budget exceeds authority ceiling")
		}
	}
	return nil
}

func (b ExecutionBudget) values() []*uint64 {
	return []*uint64{b.MaxSteps, b.InputTokens, b.OutputTokens, b.ReasoningTokens, b.CostMicros, b.WallMilliseconds}
}

// detached preserves unset and explicit zero without sharing pointers with the
// caller or other approved limits. Fresh receipts must match decoded replays.
func (l ExecutionLimits) detached() ExecutionLimits {
	copyValue := func(value *uint64) *uint64 {
		if value == nil {
			return nil
		}
		copy := *value
		return &copy
	}
	b := l.Budget
	l.Budget = ExecutionBudget{
		MaxSteps: copyValue(b.MaxSteps), InputTokens: copyValue(b.InputTokens),
		OutputTokens: copyValue(b.OutputTokens), ReasoningTokens: copyValue(b.ReasoningTokens),
		CostMicros: copyValue(b.CostMicros), WallMilliseconds: copyValue(b.WallMilliseconds),
	}
	return l
}

// UpdateExecutionPolicy commits a Project-wide CAS revision and command receipt
// atomically. It does not mutate RuntimePolicy, any Run, or either owner's ledger.
func (r Root) UpdateExecutionPolicy(ctx context.Context, caller ExecutionPolicyCaller, c UpdateExecutionPolicyCommand) (ExecutionPolicyReceipt, error) {
	var out ExecutionPolicyReceipt
	if err := caller.validate(c.Project); err != nil {
		return out, err
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	if err := validateUTF8Value(reflect.ValueOf(c), "execution_policy.command"); err != nil {
		return out, err
	}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	digest := commandDigest("update_execution_policy", struct {
		Principal string
		Command   UpdateExecutionPolicyCommand
	}{caller.Principal, c})
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil || found {
			return err
		}
		if blank(c.Reason) {
			return invalid(InvalidPolicy, "execution_policy.reason", "approval reason required")
		}
		if err = validateExecutionLimits(c.Limits, caller.CrewCeiling); err != nil {
			return err
		}
		if err = validateExecutionLimits(c.Limits, caller.ProjectCeiling); err != nil {
			return err
		}
		current, err := loadExecutionPolicy(ctx, tx, c.Project, 0)
		if err != nil {
			return err
		}
		if current.Revision != c.ExpectedRevision || current.Revision >= math.MaxInt64 {
			return ErrExecutionPolicyStale
		}
		out = ExecutionPolicyReceipt{Project: c.Project, CommandID: c.CommandID, Revision: current.Revision + 1, Principal: caller.Principal, AuthorityRevision: caller.AuthorityRevision, CrewCeiling: caller.CrewCeiling.detached(), ProjectCeiling: caller.ProjectCeiling.detached(), Limits: c.Limits.detached(), Reason: c.Reason}
		out.Digest = commandDigest("execution_policy_snapshot", out)
		if err = persistExecutionPolicy(ctx, tx, out); err != nil {
			return err
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, string(c.Project), "", digest, out)
	})
	if err != nil {
		return ExecutionPolicyReceipt{}, err
	}
	return out, nil
}
