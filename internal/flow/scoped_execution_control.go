package flow

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"slices"
	"unicode/utf8"
)

var ErrExecutionHeld = errors.New("execution_held: target or ancestor is stopped")
var ErrExecutionStartStale = errors.New("execution_start_stale: fresh start preview required")

type ExecutionTargetKind string

const (
	TargetProject ExecutionTargetKind = "project"
	TargetGoal    ExecutionTargetKind = "goal"
	TargetTask    ExecutionTargetKind = "task"
)

type ExecutionTarget struct {
	Kind    ExecutionTargetKind `json:",omitzero"`
	Project ProjectKey
	Goal    GoalID `json:",omitempty"`
	Task    TaskID `json:",omitempty"`
}

func (target ExecutionTarget) canonical() (ExecutionTarget, error) {
	if target.Kind == "" {
		switch {
		case target.Task != "":
			target.Kind = TargetTask
		case target.Goal != "":
			target.Kind = TargetGoal
		default:
			target.Kind = TargetProject
		}
	}
	valid := validExecutionTargetID(target.Project)
	switch target.Kind {
	case TargetProject:
		valid = valid && target.Goal == "" && target.Task == ""
	case TargetGoal:
		valid = valid && validExecutionTargetID(target.Goal) && target.Task == ""
	case TargetTask:
		valid = valid && validExecutionTargetID(target.Goal) && validExecutionTargetID(target.Task)
	default:
		valid = false
	}
	if !valid {
		return ExecutionTarget{}, invalid(InvalidScope, "execution_target", "canonical Project, Goal, or Task required")
	}
	return target, nil
}

func validExecutionTargetID[S ~string](value S) bool {
	return !blank(value) && utf8.ValidString(string(value))
}

type ExecutionStartMode string

const (
	StartExact       ExecutionStartMode = "exact"
	StartThroughTask ExecutionStartMode = "through_task"
)

type ExecutionStartPreviewRequest struct {
	Target ExecutionTarget
	Mode   ExecutionStartMode
}

type ExecutionStartPreview struct {
	Target         ExecutionTarget
	Mode           ExecutionStartMode
	HoldGeneration uint64
	ScopeRevision  uint64
	Graphs         []ScopeGraphRevision
	Members        []ScopeTaskRef
	Added          []ScopeTaskRef
	HoldBlockers   []ExecutionTarget
	Blockers       []string
	Disposition    string
	Digest         [32]byte
}

const (
	StartAccepted        = "accepted"
	StartAcceptedBlocked = "accepted_but_blocked"
	StartAlreadyRunning  = "already_running"
	StartCompleted       = "completed"
	StartEmpty           = "empty"
)

type StartExecutionCommand struct {
	Target                 ExecutionTarget
	CommandID              string
	Mode                   ExecutionStartMode
	ExpectedHoldGeneration uint64
	ExpectedScopeRevision  uint64
	ExpectedGraphs         []ScopeGraphRevision
	PreviewDigest          [32]byte
	Reason                 string
	CurrentCrew            *CrewConfigurationStop `json:"-"`
	ContinuationReadyRuns  map[string]bool        `json:"-"`
}

type ExecutionStartSource struct {
	Run          string
	ResultDigest [32]byte
}

type ExecutionStartSourceBlocker struct {
	Run    string
	Reason string
}

type ExecutionStartReceipt struct {
	Kind           string
	Target         ExecutionTarget
	CommandID      string
	Mode           ExecutionStartMode
	HoldGeneration uint64
	ScopeRevision  uint64
	Graphs         []ScopeGraphRevision
	Members        []ScopeTaskRef
	Added          []ScopeTaskRef
	StoppedRuns    []string
	Sources        []ExecutionStartSource
	SourceBlockers []ExecutionStartSourceBlocker
	Paths          []TaskCompletionPath
	Disposition    string
	Blockers       []string
	Principal      string
	Reason         string
}

type StopExecutionCommand struct {
	Target             ExecutionTarget
	CommandID          string
	ExpectedGeneration uint64
	Reason             string
}

type ExecutionStopReceipt struct {
	Target            ExecutionTarget
	CommandID         string
	Generation        uint64
	Active            bool
	Runs              []string
	Principal         string
	AuthorityRevision string
	Reason            string
	Digest            [32]byte
}

type ExecutionTargetQuery struct {
	Target        ExecutionTarget
	Hold          ExecutionStopReceipt
	Blockers      []ExecutionTarget
	ScopeRevision uint64
}

func normalizeStartRequest(request ExecutionStartPreviewRequest) (ExecutionStartPreviewRequest, error) {
	target, err := request.Target.canonical()
	if err != nil {
		return request, err
	}
	request.Target = target
	if request.Mode == "" {
		request.Mode = StartExact
	}
	if request.Mode != StartExact && (request.Mode != StartThroughTask || target.Kind != TargetTask) {
		return request, invalid(InvalidScope, "execution_start.mode", "through-task mode requires a Task target")
	}
	return request, nil
}

// PreviewExecutionStart freezes current membership and Graph identity without
// mutating scope or hold state. It grants no claim authority.
func (r Root) PreviewExecutionStart(ctx context.Context, caller ExecutionPolicyCaller, request ExecutionStartPreviewRequest) (out ExecutionStartPreview, err error) {
	request, err = normalizeStartRequest(request)
	if err != nil {
		return out, err
	}
	if err = caller.validate(request.Target.Project); err != nil {
		return out, err
	}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	s := r.store
	s.admission.Lock()
	defer s.admission.Unlock()
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed || s.runtime.epoch == 0 {
		return out, ErrRuntimeUnavailable
	}
	conn, err := s.connection(ctx)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer func() {
		if rollbackErr := tx.Rollback(); !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	return buildExecutionStartPreview(ctx, tx, request, &s.runtime)
}

func (r Root) StartExecution(ctx context.Context, caller ExecutionPolicyCaller, command StartExecutionCommand) (out ExecutionStartReceipt, err error) {
	request, command, digest, err := prepareStartExecutionCommand(caller, command)
	if err != nil {
		return out, err
	}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, command.Target.Project, command.CommandID, digest, &out)
		if err != nil || found {
			return err
		}
		preview, err := buildExecutionStartPreview(ctx, tx, request, &r.store.runtime)
		if err != nil {
			return err
		}
		if !executionStartPreviewMatches(preview, command) {
			return ErrExecutionStartStale
		}
		hold, err := loadExecutionHold(ctx, tx, command.Target)
		if err != nil {
			return err
		}
		scope, err := loadExecutionScope(ctx, tx, command.Target.Project)
		if err != nil {
			return err
		}
		if err = clearExecutionHold(ctx, tx, command.Target, command.ExpectedHoldGeneration); err != nil {
			return err
		}
		scope, err = installExecutionStartScope(ctx, tx, command.CommandID, preview, scope)
		if err != nil {
			return err
		}
		out = ExecutionStartReceipt{Kind: "execution_start", Target: command.Target, CommandID: command.CommandID, Mode: command.Mode, HoldGeneration: hold.Generation, ScopeRevision: scope.Revision, Graphs: preview.Graphs, Members: scope.Members, Added: preview.Added, StoppedRuns: hold.Runs, Disposition: preview.Disposition, Blockers: preview.Blockers, Principal: caller.Principal, Reason: command.Reason}
		if err = attachExecutionStartRecovery(ctx, tx, command, preview.Members, r.store.runtime.policy.Capacity, &out); err != nil {
			return err
		}
		if err = attachTaskCompletionPaths(ctx, tx, command, preview.Members, &r.store.runtime, &out); err != nil {
			return err
		}
		return persistCommand(ctx, tx, command.Target.Project, command.CommandID, string(command.Target.Project), "", digest, out)
	})
	if err != nil {
		return ExecutionStartReceipt{}, err
	}
	return out, nil
}

func installExecutionStartScope(ctx context.Context, tx *sql.Tx, commandID string, preview ExecutionStartPreview, scope ExecutionScopeReceipt) (ExecutionScopeReceipt, error) {
	if len(preview.Added) == 0 {
		return scope, nil
	}
	if scope.Revision >= math.MaxInt64 {
		return scope, ErrExecutionStartStale
	}
	members := make(map[ScopeTaskRef]bool, len(scope.Members)+len(preview.Members))
	for _, ref := range scope.Members {
		members[ref] = true
	}
	for _, ref := range preview.Members {
		members[ref] = true
	}
	// Admission must see the new membership before the final receipt exists.
	// SQLite still verifies its receipt foreign key at transaction commit.
	if _, err := tx.ExecContext(ctx, "PRAGMA defer_foreign_keys=ON"); err != nil {
		return scope, err
	}
	next := ExecutionScopeReceipt{Project: preview.Target.Project, CommandID: commandID, Revision: scope.Revision + 1, Selection: scope.Selection, Graphs: preview.Graphs, PreviewDigest: preview.Digest, Members: sortedScopeRefs(members), Change: ScopeChange{Kind: "add", Added: preview.Added, Retained: scope.Members}}
	return next, persistExecutionScope(ctx, tx, next)
}

func prepareStartExecutionCommand(caller ExecutionPolicyCaller, command StartExecutionCommand) (ExecutionStartPreviewRequest, StartExecutionCommand, [32]byte, error) {
	request, err := normalizeStartRequest(ExecutionStartPreviewRequest{Target: command.Target, Mode: command.Mode})
	if err != nil {
		return request, command, [32]byte{}, err
	}
	command.Target, command.Mode = request.Target, request.Mode
	command.ExpectedGraphs = sortValues(command.ExpectedGraphs)
	if err = caller.validate(command.Target.Project); err != nil {
		return request, command, [32]byte{}, err
	}
	if err = validateCommandIdentity(command.Target.Project, command.CommandID); err != nil {
		return request, command, [32]byte{}, err
	}
	if blank(command.Reason) || !utf8.ValidString(command.Reason) {
		return request, command, [32]byte{}, invalid(InvalidPolicy, "execution_start.reason", "operator reason required")
	}
	digest := commandDigest("start_execution", struct {
		Principal string
		Command   StartExecutionCommand
	}{caller.Principal, command})
	return request, command, digest, nil
}

func executionStartPreviewMatches(preview ExecutionStartPreview, command StartExecutionCommand) bool {
	return preview.HoldGeneration == command.ExpectedHoldGeneration &&
		preview.ScopeRevision == command.ExpectedScopeRevision &&
		slices.Equal(preview.Graphs, command.ExpectedGraphs) &&
		preview.Digest == command.PreviewDigest
}

func (r Root) StopExecution(ctx context.Context, caller ExecutionPolicyCaller, command StopExecutionCommand) (out ExecutionStopReceipt, err error) {
	command.Target, err = command.Target.canonical()
	if err != nil {
		return out, err
	}
	if err = caller.validate(command.Target.Project); err != nil {
		return out, err
	}
	if err = validateCommandIdentity(command.Target.Project, command.CommandID); err != nil {
		return out, err
	}
	if blank(command.Reason) || !utf8.ValidString(command.Reason) {
		return out, invalid(InvalidPolicy, "execution_stop.reason", "operator reason required")
	}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	digest := commandDigest("stop_execution", struct {
		Principal string
		Command   StopExecutionCommand
	}{caller.Principal, command})
	var dispatches []ExecutionDispatch
	r.store.admission.Lock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, command.Target.Project, command.CommandID, digest, &out)
		if err != nil {
			return err
		}
		if found {
			current, loadErr := loadExecutionHold(ctx, tx, command.Target)
			if loadErr != nil || !current.Active || current.Generation != out.Generation {
				return loadErr
			}
			dispatches, err = loadExecutionTargetDispatches(ctx, tx, command.Target)
			return err
		}
		exists, err := executionTargetExists(ctx, tx, command.Target)
		if err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		current, err := loadExecutionHold(ctx, tx, command.Target)
		if err != nil {
			return err
		}
		if current.Generation != command.ExpectedGeneration {
			return ErrExecutionStartStale
		}
		generation := current.Generation
		runs := current.Runs
		if !current.Active {
			if generation >= math.MaxInt64 {
				return ErrExecutionStartStale
			}
			generation++
			runs, err = loadExecutionTargetRuns(ctx, tx, command.Target)
			if err != nil {
				return err
			}
		}
		dispatches, err = loadExecutionTargetDispatches(ctx, tx, command.Target)
		if err != nil {
			return err
		}
		out = ExecutionStopReceipt{Target: command.Target, CommandID: command.CommandID, Generation: generation, Active: true, Runs: runs, Principal: caller.Principal, AuthorityRevision: caller.AuthorityRevision, Reason: command.Reason}
		out.Digest = commandDigest("execution_stop_snapshot", out)
		return persistExecutionStop(ctx, tx, command, digest, out, dispatches)
	})
	r.store.admission.Unlock()
	if err != nil {
		return ExecutionStopReceipt{}, err
	}
	r.notifyExecutionStop(ExecutionStopEvent{Target: out.Target, Generation: out.Generation, Dispatches: dispatches})
	return out, nil
}

func (r Root) QueryExecutionTarget(ctx context.Context, caller ExecutionPolicyCaller, target ExecutionTarget) (out ExecutionTargetQuery, err error) {
	target, err = target.canonical()
	if err != nil {
		return out, err
	}
	if err = caller.validate(target.Project); err != nil {
		return out, err
	}
	return r.queryExecutionTarget(ctx, target)
}

func (r Root) QueryExecutionTargetEvidence(ctx context.Context, target ExecutionTarget) (out ExecutionTargetQuery, err error) {
	target, err = target.canonical()
	if err != nil {
		return out, err
	}
	return r.queryExecutionTarget(ctx, target)
}

func (r Root) queryExecutionTarget(ctx context.Context, target ExecutionTarget) (out ExecutionTargetQuery, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	s := r.store
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed {
		return out, ErrRuntimeUnavailable
	}
	conn, err := s.connection(ctx)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	exists, err := executionTargetExists(ctx, tx, target)
	if err != nil {
		return out, err
	}
	if !exists {
		return out, ErrNotFound
	}
	out.Target = target
	out.Hold, err = loadExecutionHold(ctx, tx, target)
	if err != nil {
		return out, err
	}
	out.Blockers, err = loadEffectiveExecutionHolds(ctx, tx, target)
	if err != nil {
		return out, err
	}
	scope, err := loadExecutionScope(ctx, tx, target.Project)
	out.ScopeRevision = scope.Revision
	return out, err
}
