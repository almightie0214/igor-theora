package bridge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// MaestroObservation is the read-only peer response mapped by the trusted host
// from incident.QueryProject. Bridge does not link the Maestro process/store.
type MaestroObservation struct {
	Kind                   string `json:",omitempty"`
	WakeCondition          string `json:",omitempty"`
	AnalysisRun, NextOwner string
	Identity               string
	Source                 string
	Goal                   flow.GoalID
	Task                   flow.TaskID
	State                  string
	AnalysisNode           flow.NodeID
	DecisionAction         string `json:",omitempty"`
	DecisionState          string `json:",omitempty"`
	DecisionReason         string `json:",omitempty"`
}

// ExecutionCursor is a vector, not a cross-owner transaction or command receipt.
// A reconnect always replaces snapshots; events only invalidate views and are
// deduplicated by (Project, owner, sequence). Cursors survive API session restart.
type ExecutionCursor struct {
	Project   flow.ProjectKey
	Goal      flow.GoalID
	Flow      int64
	Studio    int64
	Revisions map[string][32]byte
}

type ExecutionProjectionRequest struct {
	Project flow.ProjectKey
	Goal    flow.GoalID
	Limit   int
	Cursor  *ExecutionCursor
}

// ProjectionPart distinguishes an absent owner record from a retryable failure.
// Stale means the caller's prior snapshot could not be refreshed. Old data is not
// echoed as fresh; clients may retain it only while showing this status.
type ProjectionPart[T any] struct {
	Status     string
	ObservedAt time.Time
	Stale      bool
	Retryable  bool
	Error      string
	Revision   [32]byte
	Changed    bool
	Data       *T
}

type ExecutionProjection struct {
	ObservedAt time.Time
	Cursor     ExecutionCursor
	Reset      bool
	Flow       ProjectionPart[flow.ExecutionQuery]
	Crew       ProjectionPart[crew.ConfigRevision]
	Studio     ProjectionPart[studio.ExecutionQuery]
	Maestro    ProjectionPart[[]MaestroObservation]
	Briefings  []ExecutionBriefing
}

func (h *LocalAPI) executionRoutes(rt *bridgeRuntime) {
	h.runRoutes(rt)
	h.routes["/api/execution/query"] = localRoute{execute: localCommand(func(ctx context.Context, q ExecutionProjectionRequest) (any, error) {
		return h.queryExecution(ctx, rt, q)
	})}
	h.routes["/api/execution/control/preview"] = localRoute{execute: localCommand(func(ctx context.Context, c localExecutionStartPreview) (any, error) {
		return rt.root.flow.PreviewExecutionStart(ctx, h.flowCaller(), flow.ExecutionStartPreviewRequest{
			Target: localExecutionTarget(c.Project, c.Kind, c.Goal, c.Task), Mode: c.Mode,
		})
	})}
	h.routes["/api/execution/control/start"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c localExecutionStartCommand) (any, error) {
		command := flow.StartExecutionCommand{Target: localExecutionTarget(c.Project, c.Kind, c.Goal, c.Task), CommandID: c.CommandID, Mode: c.Mode,
			ExpectedHoldGeneration: c.ExpectedHoldGeneration, ExpectedScopeRevision: c.ExpectedScopeRevision,
			ExpectedGraphs: c.ExpectedGraphs, PreviewDigest: c.PreviewDigest, Reason: c.Reason}
		return (&developmentSession{rt: rt}).startExecution(ctx, h.flowCaller(), command)
	})}
	h.routes["/api/execution/control/stop"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c localExecutionStopCommand) (any, error) {
		return rt.root.flow.StopExecution(ctx, h.flowCaller(), flow.StopExecutionCommand{
			Target: localExecutionTarget(c.Project, c.Kind, c.Goal, c.Task), CommandID: c.CommandID,
			ExpectedGeneration: c.ExpectedGeneration, Reason: c.Reason,
		})
	})}
	h.routes["/api/execution/control/query"] = localRoute{execute: localCommand(func(ctx context.Context, q localQuery) (any, error) {
		return h.queryExecutionControls(ctx, rt, q.Project)
	})}
}

type ExecutionControlObservation struct {
	State      string
	Reason     string `json:",omitempty"`
	Generation uint64 `json:",omitzero"`
}

type ExecutionTargetControl struct {
	Target      flow.ExecutionTarget
	Action      string
	Through     bool
	Reason      string
	Disposition string
	Blockers    []string
	Intent      ExecutionControlObservation
	Local       ExecutionControlObservation
	Recovery    ExecutionControlObservation
	Effects     ExecutionControlObservation
	Usage       ExecutionControlObservation
}

type ExecutionControlProjection struct {
	Project       flow.ProjectKey
	ScopeRevision uint64
	Pause         flow.ExecutionControlReceipt
	Targets       []ExecutionTargetControl
}

type executionControlIndexes struct {
	scope, taskStopped map[flow.ScopeTaskRef]bool
	existing           map[string]bool
	runs               map[flow.ScopeTaskRef][]flow.ExecutionTargetRun
	runIDs             []string
}

func (h *LocalAPI) queryExecutionControls(ctx context.Context, rt *bridgeRuntime, project flow.ProjectKey) (ExecutionControlProjection, error) {
	owner := rt.root.flow
	list, err := owner.QueryTaskList(ctx, project)
	if err != nil {
		return ExecutionControlProjection{}, err
	}
	targets := []flow.ExecutionTarget{{Kind: flow.TargetProject, Project: project}}
	states := make(map[flow.ExecutionTarget][]flow.TaskState)
	refs := make(map[flow.ExecutionTarget][]flow.ScopeTaskRef)
	taskStates := make(map[flow.ScopeTaskRef]flow.TaskState)
	for _, goal := range list.Goals {
		goalTarget := flow.ExecutionTarget{Kind: flow.TargetGoal, Project: project, Goal: goal.Bundle.ID}
		targets = append(targets, goalTarget)
		for _, task := range goal.Bundle.Tasks {
			target := flow.ExecutionTarget{Kind: flow.TargetTask, Project: project, Goal: goal.Bundle.ID, Task: task.ID}
			ref := flow.ScopeTaskRef{Goal: goal.Bundle.ID, Task: task.ID}
			targets = append(targets, target)
			state := goal.Tasks[task.ID]
			taskStates[ref] = state
			states[target] = []flow.TaskState{state}
			states[goalTarget] = append(states[goalTarget], state)
			states[targets[0]] = append(states[targets[0]], state)
			refs[target] = []flow.ScopeTaskRef{ref}
			refs[goalTarget] = append(refs[goalTarget], ref)
			refs[targets[0]] = append(refs[targets[0]], ref)
		}
	}
	snapshot, err := owner.QueryExecutionTargets(ctx, h.flowCaller(), project, targets)
	if err != nil {
		return ExecutionControlProjection{}, err
	}
	out := ExecutionControlProjection{Project: project, Pause: snapshot.Control, ScopeRevision: snapshot.Scope.Revision}
	indexes := indexExecutionControls(snapshot)
	studioRuns, err := rt.agents.store.QueryExecutionRuns(ctx, string(project), indexes.runIDs, 0, studio.MaxQueryEntries)
	if err != nil {
		return ExecutionControlProjection{}, err
	}
	budgets := make(map[string]*studio.ExecutionBudgetObservation, len(studioRuns.Runs))
	for _, run := range studioRuns.Runs {
		budgets[run.NodeRun] = run.Budget
	}
	for i, target := range targets {
		query := snapshot.Targets[i]
		enabled, descendantsStopped := executionTargetAvailability(refs[target], taskStates, indexes.scope, indexes.taskStopped)
		effects, usage := executionTargetCertainty(refs[target], indexes.runs, budgets)
		recovery := runtimeRecoveryAvailable(refs[target], indexes.runs)
		out.Targets = append(out.Targets, projectExecutionTargetControl(target, states[target], query, enabled, descendantsStopped, recovery, hasExistingExecution(query.Hold.Runs, indexes.existing), effects, usage))
	}
	return out, nil
}

func indexExecutionControls(snapshot flow.ExecutionTargetsQuery) executionControlIndexes {
	out := executionControlIndexes{
		scope:       make(map[flow.ScopeTaskRef]bool, len(snapshot.Scope.Members)),
		taskStopped: make(map[flow.ScopeTaskRef]bool),
		existing:    make(map[string]bool, len(snapshot.ExistingRuns)),
		runs:        make(map[flow.ScopeTaskRef][]flow.ExecutionTargetRun),
	}
	for _, ref := range snapshot.Scope.Members {
		out.scope[ref] = true
	}
	for _, run := range snapshot.ExistingRuns {
		out.existing[run.Run] = true
	}
	for _, query := range snapshot.Targets {
		if query.Target.Kind == flow.TargetTask {
			out.taskStopped[flow.ScopeTaskRef{Goal: query.Target.Goal, Task: query.Target.Task}] = len(query.Blockers) != 0
		}
	}
	for _, run := range snapshot.Runs {
		out.runs[run.Ref] = append(out.runs[run.Ref], run)
		out.runIDs = append(out.runIDs, run.Run)
	}
	return out
}

func projectExecutionTargetControl(target flow.ExecutionTarget, states []flow.TaskState, query flow.ExecutionTargetQuery, enabled, descendantsStopped, recovery, existing bool, effects, usage ExecutionControlObservation) ExecutionTargetControl {
	item := ExecutionTargetControl{Target: target}
	active, complete := false, len(states) != 0
	for _, state := range states {
		active = active || state == flow.TaskActive
		complete = complete && state == flow.TaskSucceeded
	}
	item.Through = target.Kind == flow.TargetTask && !complete && onlySelfExecutionHold(target, query.Blockers)
	switch {
	case query.Hold.Active:
		applyStoppedExecutionControl(&item, query.Hold, existing)
	case len(query.Blockers) != 0:
		item.Action, item.Reason = "none", "ancestor_stopped"
		item.Intent = ExecutionControlObservation{State: "blocked", Reason: "ancestor_stopped"}
		item.Local, item.Recovery = ExecutionControlObservation{State: "idle"}, ExecutionControlObservation{State: "waiting", Reason: "ancestor_stopped"}
	case complete || len(states) == 0:
		applyTerminalExecutionControl(&item, complete)
	case descendantsStopped:
		item.Action, item.Reason = "none", "descendants_stopped"
		item.Intent = ExecutionControlObservation{State: "blocked", Reason: "descendants_stopped"}
		item.Local, item.Recovery = ExecutionControlObservation{State: "idle"}, ExecutionControlObservation{State: "waiting_for_start", Reason: "descendants_stopped"}
	case active:
		item.Action, item.Reason = "stop", "execution_enabled"
		item.Intent = ExecutionControlObservation{State: "started", Generation: query.Hold.Generation}
		item.Local, item.Recovery = runningExecutionObservations(true)
	case recovery:
		item.Action, item.Reason = "start", "runtime_recovery_required"
		item.Intent = ExecutionControlObservation{State: "started", Generation: query.Hold.Generation}
		item.Local, item.Recovery = ExecutionControlObservation{State: "idle"}, ExecutionControlObservation{State: "waiting_for_start", Reason: item.Reason}
	case enabled:
		item.Action, item.Reason = "stop", "execution_enabled"
		item.Intent = ExecutionControlObservation{State: "started", Generation: query.Hold.Generation}
		item.Local, item.Recovery = runningExecutionObservations(false)
	default:
		item.Action, item.Reason = "start", "scope_required"
		item.Intent, item.Local, item.Recovery = ExecutionControlObservation{State: "not_started"}, ExecutionControlObservation{State: "idle"}, ExecutionControlObservation{State: "ready"}
	}
	item.Effects, item.Usage = effects, usage
	return item
}

func applyStoppedExecutionControl(item *ExecutionTargetControl, hold flow.ExecutionStopReceipt, existing bool) {
	item.Action, item.Reason = "start", "self_stopped"
	item.Intent = ExecutionControlObservation{State: "stopped", Reason: hold.Reason, Generation: hold.Generation}
	item.Recovery = ExecutionControlObservation{State: "waiting_for_start", Reason: "self_stopped"}
	switch {
	case len(hold.Runs) == 0:
		item.Local = ExecutionControlObservation{State: "no_managed_execution"}
	case !existing:
		item.Local = ExecutionControlObservation{State: "terminated"}
	default:
		item.Local = ExecutionControlObservation{State: "termination_unknown", Reason: "stop_delivered_exit_unconfirmed"}
	}
}

func applyTerminalExecutionControl(item *ExecutionTargetControl, complete bool) {
	item.Action = "none"
	item.Reason, item.Disposition = flow.StartEmpty, flow.StartEmpty
	if complete {
		item.Reason, item.Disposition = flow.StartCompleted, flow.StartCompleted
	}
	item.Intent, item.Local, item.Recovery = ExecutionControlObservation{State: "complete"}, ExecutionControlObservation{State: "idle"}, ExecutionControlObservation{State: "complete"}
}

func runningExecutionObservations(active bool) (ExecutionControlObservation, ExecutionControlObservation) {
	if active {
		return ExecutionControlObservation{State: "running"}, ExecutionControlObservation{State: "running"}
	}
	return ExecutionControlObservation{State: "idle"}, ExecutionControlObservation{State: "ready"}
}

func executionTargetCertainty(refs []flow.ScopeTaskRef, runs map[flow.ScopeTaskRef][]flow.ExecutionTargetRun, budgets map[string]*studio.ExecutionBudgetObservation) (ExecutionControlObservation, ExecutionControlObservation) {
	var selected []flow.ExecutionTargetRun
	for _, ref := range refs {
		selected = append(selected, runs[ref]...)
	}
	if len(selected) == 0 {
		return ExecutionControlObservation{State: "none"}, ExecutionControlObservation{State: "none"}
	}
	effects, usage := ExecutionControlObservation{State: "settled"}, ExecutionControlObservation{State: "confirmed"}
	for _, run := range selected {
		if run.EffectState != "settled" {
			effects = ExecutionControlObservation{State: "unconfirmed", Reason: "query_exact_run_evidence"}
		}
		budget := budgets[run.Run]
		if budget == nil || budget.UnknownUsage != 0 {
			usage = ExecutionControlObservation{State: "unconfirmed", Reason: "query_exact_run_evidence"}
		}
	}
	return effects, usage
}

func onlySelfExecutionHold(target flow.ExecutionTarget, blockers []flow.ExecutionTarget) bool {
	return len(blockers) == 0 || len(blockers) == 1 && blockers[0] == target
}

func executionTargetAvailability(refs []flow.ScopeTaskRef, states map[flow.ScopeTaskRef]flow.TaskState, scope, taskStopped map[flow.ScopeTaskRef]bool) (bool, bool) {
	enabled, allStopped := false, false
	for _, ref := range refs {
		if states[ref] == flow.TaskSucceeded {
			continue
		}
		if !scope[ref] {
			return false, false
		}
		if taskStopped[ref] {
			allStopped = true
			continue
		}
		enabled = true
	}
	return enabled, allStopped && !enabled
}

func hasExistingExecution(runs []string, existing map[string]bool) bool {
	for _, run := range runs {
		if existing[run] {
			return true
		}
	}
	return false
}

func (h *LocalAPI) queryExecution(ctx context.Context, rt *bridgeRuntime, q ExecutionProjectionRequest) (ExecutionProjection, error) {
	previous, out, err := executionCursor(q)
	if err != nil {
		return out, err
	}
	queryFlowProjection(ctx, rt, q, previous, &out)
	queryCrewProjection(ctx, rt, q, previous, &out)
	queryStudioProjection(ctx, rt, q, previous, &out)
	out.Maestro = rt.agents.queryMaestro(ctx, q.Project, previous.Revisions["maestro"])
	if out.Maestro.Status == "ok" {
		out.Cursor.Revisions["maestro"] = out.Maestro.Revision
	}
	out.Briefings = composeExecutionBriefings(out)
	return out, nil
}

func executionCursor(q ExecutionProjectionRequest) (ExecutionCursor, ExecutionProjection, error) {
	out := ExecutionProjection{ObservedAt: time.Now().UTC()}
	if !localOwnerIdentity(string(q.Goal)) || q.Limit < 1 || q.Limit > studio.MaxQueryEntries {
		return ExecutionCursor{}, out, errLocalJSON
	}
	previous := ExecutionCursor{Project: q.Project, Goal: q.Goal}
	if q.Cursor != nil {
		previous = *q.Cursor
	}
	if previous.Project != q.Project || previous.Goal != q.Goal || previous.Flow < 0 || previous.Studio < 0 {
		return ExecutionCursor{}, out, errLocalJSON
	}
	out.Cursor = ExecutionCursor{Project: q.Project, Goal: q.Goal, Flow: previous.Flow, Studio: previous.Studio, Revisions: maps.Clone(previous.Revisions)}
	if out.Cursor.Revisions == nil {
		out.Cursor.Revisions = make(map[string][32]byte)
	}
	return previous, out, nil
}

func queryFlowProjection(ctx context.Context, rt *bridgeRuntime, q ExecutionProjectionRequest, previous ExecutionCursor, out *ExecutionProjection) {
	f, err := rt.root.flow.QueryExecution(ctx, q.Project, q.Goal, previous.Flow, q.Limit)
	out.Flow = projectionPartAt(f, err, f.Revision, previous.Revisions["flow"], f.ObservedAt)
	if err == nil {
		out.Cursor.Flow, out.Reset, out.Cursor.Revisions["flow"] = f.Next, f.Reset, f.Revision
	}
}

func queryCrewProjection(ctx context.Context, rt *bridgeRuntime, q ExecutionProjectionRequest, previous ExecutionCursor, out *ExecutionProjection) {
	c, err := rt.root.crew.QueryCurrent(ctx, crew.ProjectKey(q.Project))
	out.Crew = projectionPart(c, err, projectionDigest(c), previous.Revisions["crew"])
	if err == nil {
		out.Cursor.Revisions["crew"] = out.Crew.Revision
	}
}

func queryStudioProjection(ctx context.Context, rt *bridgeRuntime, q ExecutionProjectionRequest, previous ExecutionCursor, out *ExecutionProjection) {
	var runs []string
	if out.Flow.Data != nil {
		for _, run := range out.Flow.Data.Runs {
			runs = append(runs, run.Run)
		}
	}
	s, err := rt.agents.store.QueryExecutionRuns(ctx, string(q.Project), runs, previous.Studio, q.Limit)
	if err == nil && out.Flow.Data != nil {
		observeCurrentWorkspaces(ctx, rt.agents.store, out.Flow.Data.Tasks, &s)
		err = studio.RefreshExecutionRevision(&s)
	}
	out.Studio = projectionPartAt(s, err, s.Revision, previous.Revisions["studio"], s.ObservedAt)
	if err == nil {
		out.Cursor.Studio, out.Reset, out.Cursor.Revisions["studio"] = s.Next, out.Reset || s.Reset, s.Revision
	}
}

func observeCurrentWorkspaces(ctx context.Context, store *studio.Store, tasks map[flow.TaskID]flow.TaskExecutionBriefing, query *studio.ExecutionQuery) {
	current := make(map[string]bool, len(tasks))
	for _, task := range tasks {
		for _, run := range task.CurrentRuns {
			current[run] = true
		}
	}
	for i := range query.Runs {
		if current[query.Runs[i].NodeRun] {
			query.Runs[i].Workspace = store.ObserveExecutionWorkspace(ctx, query.Runs[i])
		}
	}
}

func projectionDigest(data any) [32]byte {
	raw, _ := json.Marshal(data)
	return sha256.Sum256(raw)
}

func projectionPart[T any](data T, err error, revision, previous [32]byte) ProjectionPart[T] {
	return projectionPartAt(data, err, revision, previous, time.Now().UTC())
}

func projectionPartAt[T any](data T, err error, revision, previous [32]byte, observed time.Time) ProjectionPart[T] {
	if observed.IsZero() {
		observed = time.Now().UTC()
	}
	if err == nil {
		return ProjectionPart[T]{Status: "ok", ObservedAt: observed, Revision: revision, Changed: revision != previous, Data: &data}
	}
	status, retryable := "query_failed", true
	if errors.Is(err, flow.ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
		status, retryable = "not_found", false
	}
	// Owner errors may include private paths or command payloads. Expose a stable
	// retry reason, never the raw database/provider error or optimistic empty data.
	return ProjectionPart[T]{Status: status, ObservedAt: observed, Stale: previous != [32]byte{}, Retryable: retryable, Error: status, Revision: previous}
}
