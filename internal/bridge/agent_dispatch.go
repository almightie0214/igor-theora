package bridge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/nativeprocess"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// AgentBinding is trusted server configuration for an executor_key, not model
// input. Crew revisions and output mappings must be explicit, never inferred
// from provider model names. No scheduler or Room dispatch is installed here.
type AgentBinding struct {
	AutoCrew bool // Project work selects through Flow requirements at fresh admission.
	// A failed host binding still declares its execution scope for Flow coverage.
	// Fresh admission rejects it before budget, Crew assignment or model effects.
	AdmissionError         error `json:"-"`
	BudgetConductor        *crew.ResolveRequest
	ProcessTools           bool
	BindProcess            func(context.Context, studio.WorktreeReceipt, studio.ExecutionScope, crew.ResolveRequest) (studio.ExecutionScope, *studio.ToolEffectAuthority, error) `json:"-"`
	ImplementationPrevious *studio.RunManifest                                                                                                                                   `json:"-"`
	Development            *DevelopmentBinding
	FixPreviousLane        *studio.LaneRef // Trusted predecessor fence; required for fix_assignment inputs.
	ExecutorKey            string
	Crew                   crew.ResolveRequest
	Execution              studio.ExecutionScope
	Budget                 studio.BudgetSnapshot
	ContextView            string
	MaxOutputTokens        int
	Progress               studio.ProgressPolicy
	Output                 flow.Port
	Outcome                string
}

type agentRuntime struct {
	root           Root
	store          *studio.Store
	executor       *studio.AgentExecutor
	codex          *studio.CodexExecutor
	mu             sync.Mutex
	stopped        bool
	restarting     bool
	activities     int
	active         sync.WaitGroup
	cancels        map[uint64]context.CancelFunc
	dispatches     map[flow.ExecutionDispatch]context.CancelFunc
	stopObserver   func()
	next           uint64
	maestroQueries map[flow.ProjectKey]func(context.Context, flow.ProjectKey) ([]MaestroObservation, error)
}

func (a *agentRuntime) setMaestroQuery(project flow.ProjectKey, query func(context.Context, flow.ProjectKey) ([]MaestroObservation, error)) {
	if query == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.maestroQueries[project] == nil {
		a.maestroQueries[project] = query
	}
}

func (a *agentRuntime) queryMaestro(ctx context.Context, project flow.ProjectKey, previous [32]byte) ProjectionPart[[]MaestroObservation] {
	a.mu.Lock()
	query := a.maestroQueries[project]
	a.mu.Unlock()
	if query == nil {
		return ProjectionPart[[]MaestroObservation]{Status: "unavailable", ObservedAt: time.Now().UTC(), Error: "Maestro query not connected", Stale: previous != [32]byte{}, Retryable: true, Revision: previous}
	}
	data, err := query(ctx, project)
	return projectionPart(data, err, projectionDigest(data), previous)
}

func newAgentRuntime(root Root) *agentRuntime {
	guard := func(ctx context.Context, claim studio.CallExecutionClaim, apply func() error) error {
		return root.flow.WithExecutionClaim(ctx, flow.ExecutionClaim{Project: flow.ProjectKey(claim.Project), RunID: claim.RunID}, apply)
	}
	runtime := &agentRuntime{root: root, store: root.studio, executor: studio.NewAgentExecutor(root.studio, studio.ExecutionAuthority{Guard: guard, TaskInput: taskInputGuard(root)}), codex: studio.NewCodexExecutor(root.studio), cancels: make(map[uint64]context.CancelFunc), dispatches: make(map[flow.ExecutionDispatch]context.CancelFunc), maestroQueries: make(map[flow.ProjectKey]func(context.Context, flow.ProjectKey) ([]MaestroObservation, error))}
	runtime.stopObserver = root.flow.ObserveExecutionStops(runtime.cancelStopped)
	return runtime
}

func (a *agentRuntime) trackDispatch(ctx context.Context, q flow.ExecutionRequest) (context.Context, func(), error) {
	ctx, cancel := context.WithCancel(ctx)
	key := flow.DispatchIdentity(q)
	a.mu.Lock()
	if _, exists := a.dispatches[key]; exists {
		a.mu.Unlock()
		cancel()
		return nil, nil, flow.ErrStaleRun
	}
	if a.stopped || a.restarting {
		cancel()
	} else {
		a.dispatches[key] = cancel
	}
	a.mu.Unlock()
	return ctx, func() {
		cancel()
		a.mu.Lock()
		a.dispatches[key] = nil
		a.mu.Unlock()
	}, nil
}

func (a *agentRuntime) registerDispatch(ctx context.Context, q flow.ExecutionRequest) (context.Context, func(), error) {
	execution, done, err := a.trackDispatch(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	dispatch := flow.DispatchIdentity(q)
	held, err := a.root.flow.ExecutionDispatchHeld(ctx, dispatch)
	if err != nil {
		done()
		releaseErr := a.root.flow.ReleaseExecutionResources(context.WithoutCancel(ctx), flow.ExecutionClaim{Project: q.Project, RunID: q.RunID})
		return nil, nil, errors.Join(err, releaseErr)
	}
	if held {
		a.cancelStopped(flow.ExecutionStopEvent{Dispatches: []flow.ExecutionDispatch{dispatch}})
	}
	return execution, done, nil
}

func (a *agentRuntime) cancelStopped(event flow.ExecutionStopEvent) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, dispatch := range event.Dispatches {
		if cancel := a.dispatches[dispatch]; cancel != nil {
			cancel()
		}
	}
}

func (a *agentRuntime) dispatchActive(q flow.ExecutionRequest) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.dispatches[flow.DispatchIdentity(q)] != nil
}

func (a *agentRuntime) withDispatch(ctx context.Context, q flow.ExecutionRequest, work func(context.Context) (flow.SettleCommand, error)) (flow.SettleCommand, error) {
	execution, done, err := a.registerDispatch(ctx, q)
	if err != nil {
		return flow.SettleCommand{}, err
	}
	defer done()
	var command flow.SettleCommand
	workErr := execution.Err()
	if workErr == nil {
		command, workErr = work(execution)
	}
	if errors.Is(workErr, nativeprocess.ErrCleanupIncomplete) {
		return command, workErr
	}
	// Native adapters join their children before returning. Cancellation alone
	// cannot release this execution's physical resource ownership.
	releaseErr := a.root.flow.ReleaseExecutionResources(context.WithoutCancel(ctx), flow.ExecutionClaim{Project: q.Project, RunID: q.RunID})
	return command, errors.Join(workErr, releaseErr)
}

func (a *agentRuntime) begin(ctx context.Context) (context.Context, func(), error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopped || a.restarting {
		return nil, nil, studio.ErrUnavailable
	}
	ctx, cancel := context.WithCancel(ctx)
	a.next++
	id := a.next
	a.cancels[id] = cancel
	a.active.Add(1)
	return ctx, func() { cancel(); a.mu.Lock(); delete(a.cancels, id); a.mu.Unlock(); a.active.Done() }, nil
}

// Stop fences admission before cancelling and draining effect/result settlement.
// Flow and the borrowed database must remain live until this returns.
func (a *agentRuntime) Stop() {
	if a.stopObserver != nil {
		a.stopObserver()
	}
	a.mu.Lock()
	a.stopped = true
	for _, cancel := range a.cancels {
		cancel()
	}
	for _, cancel := range a.dispatches {
		if cancel != nil {
			cancel()
		}
	}
	a.mu.Unlock()
	a.active.Wait()
}

func (a *agentRuntime) executeCommand(ctx context.Context, q flow.ExecutionRequest, binding AgentBinding) (flow.SettleCommand, error) {
	if binding.Development != nil {
		return a.executeDevelopment(ctx, q, binding)
	}
	m, err := a.admit(ctx, q, binding)
	if err != nil {
		return a.admissionFailureCommand(q, err)
	}
	if err := validateAnalysisRole(m); err != nil {
		return a.admissionFailureCommand(q, err)
	}
	loop := studio.LoopCommand{Lane: m.Admission.Lane, Run: m.ID, MaxOutputTokens: binding.MaxOutputTokens, Progress: binding.Progress}
	result, executeErr := a.executeCodex(ctx, q, loop)
	if errors.Is(executeErr, studio.ErrRunWaiting) {
		return flow.SettleCommand{}, executeErr
	}
	command, err := normalizeAgentResult(q, m, result, binding, executeErr)
	if err == nil {
		operations, evidenceErr := a.store.CallOperationEvidenceForRun(ctx, m.Admission.Lane, m.ID)
		if evidenceErr != nil {
			err = evidenceErr
		} else {
			command.Calls = agentCallObservations(operations)
		}
	}
	if err == nil {
		command, err = a.captureInvestigationResult(ctx, q, m, command)
	}
	if err != nil {
		// An incomplete executor receipt cannot prove absence of effects.
		// Preserve the original claim and quarantine rather than orphan its slot.
		command = agentResultCommand(q, m)
		command.Class, command.EffectState = "effect_unknown", "unknown"
		command.RemainingWork = "reconcile missing or invalid Studio result"
	}
	return command, executeErr
}

func (a *agentRuntime) admit(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (manifest studio.RunManifest, err error) {
	defer func() {
		if err == nil {
			err = a.bindAdmittedWorkContext(ctx, q, manifest)
			if err != nil {
				manifest = studio.RunManifest{}
			}
		}
	}()
	claimMaterial, err := a.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		return studio.RunManifest{}, err
	}
	if q.ScopeRevision == 0 {
		return studio.RunManifest{}, studio.ErrConflict
	}
	request, err := studioClaimRequest(q, claimMaterial)
	if err != nil {
		return studio.RunManifest{}, err
	}
	if err = a.prepareWorkSelection(ctx, q, &request); err != nil {
		return studio.RunManifest{}, fmt.Errorf("prepare selected Session: %w", err)
	}
	// A lost admission response replays only its immutable receipt. It does not
	// restore an executor or rerun workspace/Crew/process admission side effects.
	if prior, lookupErr := a.store.WorkExecutionManifest(ctx, string(q.Project), q.RunID); lookupErr == nil {
		if prior.Admission.Origin.WorkExecution == nil || !reflect.DeepEqual(request, *prior.Admission.Origin.WorkExecution) {
			return studio.RunManifest{}, studio.ErrConflict
		}
		return prior, nil
	} else if !errors.Is(lookupErr, sql.ErrNoRows) {
		return studio.RunManifest{}, lookupErr
	}
	if b.Development == nil {
		m, handled, err := a.continueAgentWork(ctx, q, b, request)
		if handled || err != nil {
			return m, err
		}
	}
	manifest, err = a.admitFresh(ctx, q, b, request)
	if err != nil {
		return studio.RunManifest{}, fmt.Errorf("admit selected Session: %w", err)
	}
	return manifest, nil
}

// Every new execution requires the current binding, budget and Crew snapshot.
func (a *agentRuntime) admitFresh(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, request studio.WorkExecutionRequest) (studio.RunManifest, error) {
	if b.ExecutorKey != q.ExecutorKey || b.Crew.Project != crew.ProjectKey(q.Project) {
		return studio.RunManifest{}, studio.ErrConflict
	}
	if b.AdmissionError != nil {
		return studio.RunManifest{}, b.AdmissionError
	}
	var err error
	b, err = a.prepareWorkCrew(ctx, q, b)
	if err != nil {
		return studio.RunManifest{}, fmt.Errorf("selected Session Crew: %w", err)
	}
	if err := a.bindTokenBudget(ctx, q, &b, request); err != nil {
		return studio.RunManifest{}, fmt.Errorf("selected Session budget: %w", err)
	}
	snapshot, err := a.assignedCrew(ctx, q, b.Crew)
	if err != nil {
		return studio.RunManifest{}, fmt.Errorf("selected Session assignment: %w", err)
	}
	material := snapshot.Material()
	raw, err := json.Marshal(material)
	if err != nil {
		return studio.RunManifest{}, err
	}
	captured, err := studio.CaptureCrewMaterial(raw, snapshot.Digest())
	if err != nil {
		return studio.RunManifest{}, err
	}
	return a.admitOrigin(ctx, q, b, request, captured, material)
}

func (a *agentRuntime) admitOrigin(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, request studio.WorkExecutionRequest, captured studio.CrewMaterial, material crew.SnapshotMaterial) (studio.RunManifest, error) {
	if _, fix := request.Material.Inputs["assignment"]; fix {
		return a.admitFix(ctx, q, b, request, captured)
	}
	if binding := b.ImplementationPrevious; binding != nil {
		return a.store.AdmitWorkContinuation(ctx, studio.AdmissionCommand{Lane: binding.Admission.Lane, Origin: studio.ExecutionOrigin{Kind: studio.OriginWorkExecution, WorkExecution: &request}, Crew: captured, Execution: b.Execution, ContextView: binding.Admission.ContextView, Budget: b.Budget})
	}
	room, err := a.store.CreateRoom(ctx, string(q.Project), "flow-room-"+string(q.Goal))
	if err != nil {
		return studio.RunManifest{}, err
	}
	lane, err := a.store.CreateLane(ctx, room, string(material.Agent.ID), fmt.Sprintf("%x", material.Contract.Digest), "flow-lane-"+q.RunID)
	if err != nil {
		return studio.RunManifest{}, err
	}
	command := studio.AdmissionCommand{Lane: lane, Origin: studio.ExecutionOrigin{Kind: studio.OriginWorkExecution, WorkExecution: &request}, Crew: captured, Execution: b.Execution, ContextView: b.ContextView, Budget: b.Budget}
	if request.FreshRecovery != nil {
		return a.store.AdmitFreshWork(ctx, command)
	}
	return a.store.Admit(ctx, command)
}

func (a *agentRuntime) admissionFailureCommand(q flow.ExecutionRequest, cause error) (flow.SettleCommand, error) {
	c := agentResultCommand(q)
	c.Class, c.EffectState = "parked", "settled"
	c.RemainingWork = "repair admission configuration"
	c.Reason = "admission_failed"
	return c, cause
}

func (a *agentRuntime) crewConfigurationFailureCommand(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, cause error) (flow.SettleCommand, error) {
	c := a.developmentFailureCommand(ctx, q, b.Development.Stage, agentResultCommand(q), cause)
	if c.EffectState == "settled" && ctx.Err() == nil && b.Crew.Revision != 0 {
		checkpoint, err := json.Marshal(flow.CrewConfigurationStop{Revision: b.Crew.Revision, Digest: [32]byte(b.Crew.ConfigDigest)})
		if err != nil {
			return flow.SettleCommand{}, err
		}
		c.Reason, c.Checkpoint = "crew_configuration_required", checkpoint
		c.RemainingWork = "configure the current Crew Role route: " + cause.Error()
	}
	return c, cause
}
