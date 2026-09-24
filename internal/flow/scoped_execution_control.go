package flow

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"reflect"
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
	valid := !blank(target.Project) && utf8.ValidString(string(target.Project))
	switch target.Kind {
	case TargetProject:
		valid = valid && target.Goal == "" && target.Task == ""
	case TargetGoal:
		valid = valid && !blank(target.Goal) && utf8.ValidString(string(target.Goal)) && target.Task == ""
	case TargetTask:
		valid = valid && !blank(target.Goal) && !blank(target.Task) && utf8.ValidString(string(target.Goal)) && utf8.ValidString(string(target.Task))
	default:
		valid = false
	}
	if !valid {
		return ExecutionTarget{}, invalid(InvalidScope, "execution_target", "canonical Project, Goal, or Task required")
	}
	return target, nil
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
	ProviderReady          bool                   `json:"-"`
}

type ExecutionStartSource struct {
	Run          string
	ResultDigest [32]byte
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
	request, err := normalizeStartRequest(ExecutionStartPreviewRequest{Target: command.Target, Mode: command.Mode})
	if err != nil {
		return out, err
	}
	command.Target, command.Mode = request.Target, request.Mode
	command.ExpectedGraphs = sortValues(command.ExpectedGraphs)
	if err = caller.validate(command.Target.Project); err != nil {
		return out, err
	}
	if err = validateCommandIdentity(command.Target.Project, command.CommandID); err != nil {
		return out, err
	}
	if blank(command.Reason) || !utf8.ValidString(command.Reason) {
		return out, invalid(InvalidPolicy, "execution_start.reason", "operator reason required")
	}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	digest := commandDigest("start_execution", struct {
		Principal string
		Command   StartExecutionCommand
	}{caller.Principal, command})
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
		if preview.HoldGeneration != command.ExpectedHoldGeneration || preview.ScopeRevision != command.ExpectedScopeRevision || !reflect.DeepEqual(preview.Graphs, command.ExpectedGraphs) || preview.Digest != command.PreviewDigest {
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
		members := make(map[ScopeTaskRef]bool, len(scope.Members)+len(preview.Members))
		for _, ref := range scope.Members {
			members[ref] = true
		}
		for _, ref := range preview.Members {
			members[ref] = true
		}
		all := sortedScopeRefs(members)
		revision := scope.Revision
		if len(preview.Added) != 0 {
			if revision >= math.MaxInt64 {
				return ErrExecutionStartStale
			}
			revision++
		}
		out = ExecutionStartReceipt{Kind: "execution_start", Target: command.Target, CommandID: command.CommandID, Mode: command.Mode, HoldGeneration: hold.Generation, ScopeRevision: revision, Graphs: preview.Graphs, Members: all, Added: preview.Added, StoppedRuns: hold.Runs, Disposition: preview.Disposition, Blockers: preview.Blockers, Principal: caller.Principal, Reason: command.Reason}
		if err = clearExecutionHold(ctx, tx, command.Target, command.ExpectedHoldGeneration); err != nil {
			return err
		}
		out.Sources, err = prepareExecutionStartRecovery(ctx, tx, command, all, r.store.runtime.policy.Capacity)
		if err != nil {
			return err
		}
		if err = persistCommand(ctx, tx, command.Target.Project, command.CommandID, string(command.Target.Project), "", digest, out); err != nil {
			return err
		}
		if len(preview.Added) == 0 {
			return nil
		}
		next := ExecutionScopeReceipt{Project: command.Target.Project, CommandID: command.CommandID, Revision: revision, Selection: scope.Selection, Graphs: preview.Graphs, PreviewDigest: preview.Digest, Members: all, Change: ScopeChange{Kind: "add", Added: preview.Added, Retained: scope.Members}}
		return persistExecutionScope(ctx, tx, next)
	})
	if err != nil {
		return ExecutionStartReceipt{}, err
	}
	return out, nil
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
		if err = persistCommand(ctx, tx, command.Target.Project, command.CommandID, string(command.Target.Project), "", digest, out); err != nil {
			return err
		}
		return persistExecutionHold(ctx, tx, out)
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

func buildExecutionStartPreview(ctx context.Context, tx *sql.Tx, request ExecutionStartPreviewRequest, rt *runtimeState) (ExecutionStartPreview, error) {
	selection := ExecutionScopeSelection{Mode: ScopeProject}
	if request.Target.Kind != TargetProject {
		selection = ExecutionScopeSelection{Mode: ScopeGoals, Goals: []GoalID{request.Target.Goal}}
	}
	snapshot, err := loadScopePreviewSnapshot(ctx, tx, request.Target.Project, selection, rt)
	if err != nil {
		return ExecutionStartPreview{}, err
	}
	var decisions []DecisionSnapshot
	for _, goal := range snapshot.Goals {
		decisions = append(decisions, goal.Snapshot)
	}
	index, goals, err := indexScopeSnapshots(request.Target.Project, decisions)
	if err != nil {
		return ExecutionStartPreview{}, err
	}
	members, exists, completed, waiting, running := startTargetMembership(request, index, goals)
	if !exists {
		return ExecutionStartPreview{}, ErrNotFound
	}
	hold, err := loadExecutionHold(ctx, tx, request.Target)
	if err != nil {
		return ExecutionStartPreview{}, err
	}
	blockers, err := loadEffectiveExecutionHolds(ctx, tx, request.Target)
	if err != nil {
		return ExecutionStartPreview{}, err
	}
	blockers = slices.DeleteFunc(blockers, func(blocker ExecutionTarget) bool { return blocker == request.Target })
	preview := ExecutionStartPreview{Target: request.Target, Mode: request.Mode, HoldGeneration: hold.Generation, ScopeRevision: snapshot.Revision, Graphs: sortValues(snapshot.Graphs), Members: members, HoldBlockers: blockers}
	approved := make(map[ScopeTaskRef]bool, len(snapshot.Members))
	for _, ref := range snapshot.Members {
		approved[ref] = true
	}
	for _, ref := range members {
		if !approved[ref] {
			preview.Added = append(preview.Added, ref)
		}
	}
	if len(blockers) != 0 {
		preview.Blockers = append(preview.Blockers, "execution_held")
	}
	if snapshot.Control.Paused {
		preview.Blockers = append(preview.Blockers, "execution_paused")
	}
	if waiting {
		preview.Blockers = append(preview.Blockers, "waiting_dependency")
	}
	slices.Sort(preview.Blockers)
	switch {
	case request.Target.Kind == TargetProject && len(index) == 0:
		preview.Disposition = StartEmpty
	case completed:
		preview.Disposition = StartCompleted
	case len(preview.Blockers) != 0:
		preview.Disposition = StartAcceptedBlocked
	case running:
		preview.Disposition = StartAlreadyRunning
	default:
		preview.Disposition = StartAccepted
	}
	preview.Digest = commandDigest("execution_start_preview", preview)
	return preview, nil
}

func startTargetMembership(request ExecutionStartPreviewRequest, index map[ScopeTaskRef]scopeTask, goals map[GoalID]bool) (members []ScopeTaskRef, exists, completed, waiting, running bool) {
	target := request.Target
	switch target.Kind {
	case TargetProject:
		exists = true
		for ref, task := range index {
			if task.state != TaskSucceeded {
				members = append(members, ref)
			}
			running = running || len(scopeActiveRuns(task)) != 0
		}
		completed = len(index) != 0 && len(members) == 0
	case TargetGoal:
		exists = goals[target.Goal]
		for ref, task := range index {
			if ref.Goal != target.Goal {
				continue
			}
			if task.state != TaskSucceeded {
				members = append(members, ref)
			}
			running = running || len(scopeActiveRuns(task)) != 0
		}
		completed = exists && len(members) == 0
	case TargetTask:
		ref := ScopeTaskRef{Goal: target.Goal, Task: target.Task}
		task, ok := index[ref]
		exists = ok
		if !ok {
			break
		}
		running = len(scopeActiveRuns(task)) != 0
		completed = task.state == TaskSucceeded
		if !completed {
			members = append(members, ref)
		}
		if request.Mode == StartThroughTask {
			for ancestor := range scopeAncestors(task.parents, index) {
				if index[ancestor].state != TaskSucceeded {
					members = append(members, ancestor)
				}
			}
		} else {
			for ancestor := range scopeAncestors(task.parents, index) {
				waiting = waiting || index[ancestor].state != TaskSucceeded
			}
		}
	}
	set := make(map[ScopeTaskRef]bool, len(members))
	for _, ref := range members {
		set[ref] = true
	}
	return sortedScopeRefs(set), exists, completed, waiting, running
}
