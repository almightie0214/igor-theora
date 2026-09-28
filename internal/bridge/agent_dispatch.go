package bridge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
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
		return root.flow.WithExecutionClaim(ctx, flow.ExecutionClaim{Project: flow.ProjectKey(claim.Project), RunID: claim.RunID, Epoch: claim.Epoch, ClaimToken: claim.ClaimToken}, apply)
	}
	runtime := &agentRuntime{root: root, store: root.studio, executor: studio.NewAgentExecutor(root.studio, studio.ExecutionAuthority{Guard: guard}), codex: studio.NewCodexExecutor(root.studio), cancels: make(map[uint64]context.CancelFunc), dispatches: make(map[flow.ExecutionDispatch]context.CancelFunc), maestroQueries: make(map[flow.ProjectKey]func(context.Context, flow.ProjectKey) ([]MaestroObservation, error))}
	runtime.stopObserver = root.flow.ObserveExecutionStops(runtime.cancelStopped)
	return runtime
}

func (a *agentRuntime) trackDispatch(ctx context.Context, q flow.ExecutionRequest) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	key := flow.DispatchIdentity(q)
	a.mu.Lock()
	if a.stopped {
		cancel()
	} else {
		a.dispatches[key] = cancel
	}
	a.mu.Unlock()
	return ctx, func() {
		cancel()
		a.mu.Lock()
		delete(a.dispatches, key)
		a.mu.Unlock()
	}
}

func (a *agentRuntime) registerDispatch(ctx context.Context, q flow.ExecutionRequest) (context.Context, func(), error) {
	execution, done := a.trackDispatch(ctx, q)
	dispatch := flow.DispatchIdentity(q)
	held, err := a.root.flow.ExecutionDispatchHeld(ctx, dispatch)
	if err != nil {
		done()
		return nil, nil, err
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

func (a *agentRuntime) withDispatch(ctx context.Context, q flow.ExecutionRequest, work func(context.Context, *claimSettlement) (flow.SettleReceipt, error)) (flow.SettleReceipt, error) {
	execution, done, err := a.registerDispatch(ctx, q)
	if err != nil {
		return flow.SettleReceipt{}, err
	}
	defer done()
	return withAgentClaimLease(execution, q, flowClaimLeaseDuration/3, a.root.flow.RenewLease, work)
}

func (a *agentRuntime) begin(ctx context.Context) (context.Context, func(), error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopped {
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
		cancel()
	}
	a.mu.Unlock()
	a.active.Wait()
}

// DispatchNext consumes only a fresh Flow claim. Provider failures are normalized
// into NodeRun evidence, never sent to the Bridge lifecycle event channel.
func (a *agentRuntime) DispatchNext(ctx context.Context, claim flow.ClaimCommand, binding AgentBinding) (flow.SettleReceipt, error) {
	ctx, done, err := a.begin(ctx)
	if err != nil {
		return flow.SettleReceipt{}, err
	}
	defer done()
	if err = a.reconcileExecutionOperations(ctx, claim.Project, func(_ context.Context, source flow.ExecutionOperationSource) (AgentBinding, error) {
		if binding.ExecutorKey != source.Request.ExecutorKey {
			return AgentBinding{}, nil
		}
		return binding, nil
	}); err != nil {
		return flow.SettleReceipt{}, err
	}
	if binding.Development != nil {
		if err = a.reconcilePublications(ctx, claim.Project, func(flow.GoalID, flow.TaskID) (studio.IntegrationGitTarget, bool) {
			return binding.Development.IntegrationGitTarget, true
		}); err != nil {
			return flow.SettleReceipt{}, err
		}
	}
	receipt, err := a.root.flow.Claim(ctx, claim)
	if err != nil {
		return flow.SettleReceipt{}, err
	}
	if receipt.Replayed || receipt.Request == nil {
		return flow.SettleReceipt{}, studio.ErrConflict
	}
	q := *receipt.Request
	return a.withDispatch(ctx, q, func(execution context.Context, settlement *claimSettlement) (flow.SettleReceipt, error) {
		return a.executeClaim(execution, q, binding, settlement)
	})
}

func (a *agentRuntime) executeClaim(ctx context.Context, q flow.ExecutionRequest, binding AgentBinding, settlement *claimSettlement) (flow.SettleReceipt, error) {
	if binding.Development != nil {
		return a.executeDevelopment(ctx, q, binding, settlement)
	}
	m, err := a.admit(ctx, q, binding)
	if err != nil {
		return a.settleAdmissionFailure(ctx, q, err, settlement)
	}
	if err := validateAnalysisRole(m); err != nil {
		return a.settleAdmissionFailure(ctx, q, err, settlement)
	}
	loop, err := a.loopCommand(ctx, q, m, binding.MaxOutputTokens, binding.Progress, nil)
	if err != nil {
		return a.settleAdmissionFailure(ctx, q, err, settlement)
	}
	result, executeErr := a.executeCodex(ctx, q, loop)
	if errors.Is(executeErr, studio.ErrRunWaiting) {
		return flow.SettleReceipt{}, executeErr
	}
	accountUnavailable := result.Outcome == "account_unavailable"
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
		accountUnavailable = false
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if accountUnavailable {
		return settlement.cancelTask(persist, a.root.flow, command)
	}
	if m.Admission.Fix != nil && command.Class == "success" {
		return settlement.settleFix(persist, a.root.flow, command)
	}
	return settlement.settle(persist, a.root.flow, command)
}

func (a *agentRuntime) admit(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (studio.RunManifest, error) {
	claimMaterial, err := a.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		return studio.RunManifest{}, err
	}
	if !validClaimAdmission(q) {
		return studio.RunManifest{}, studio.ErrConflict
	}
	{
		m, err := a.resumedRunManifest(ctx, q)
		if !errors.Is(err, sql.ErrNoRows) {
			return m, err
		}
	}
	request, err := studioClaimRequest(q, claimMaterial)
	if err != nil {
		return studio.RunManifest{}, err
	}
	if b.Development == nil {
		m, handled, err := a.continueAgentWork(ctx, q, request)
		if handled || err != nil {
			return m, err
		}
	}
	return a.admitFresh(ctx, q, b, request)
}

// A resumed work session is authenticated above from retained owner evidence.
// Fresh admission instead requires the current binding, budget and Crew snapshot.
func (a *agentRuntime) admitFresh(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, request studio.NodeRunRequest) (studio.RunManifest, error) {
	if b.ExecutorKey != q.ExecutorKey || b.Crew.Project != crew.ProjectKey(q.Project) {
		return studio.RunManifest{}, studio.ErrConflict
	}
	if b.AdmissionError != nil {
		return studio.RunManifest{}, b.AdmissionError
	}
	var err error
	b, err = a.prepareWorkCrew(ctx, q, b)
	if err != nil {
		return studio.RunManifest{}, err
	}
	if err := a.bindTokenBudget(ctx, q, &b, request); err != nil {
		return studio.RunManifest{}, err
	}
	snapshot, err := a.assignedCrew(ctx, q, b.Crew)
	if err != nil {
		return studio.RunManifest{}, err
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

func (a *agentRuntime) admitOrigin(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, request studio.NodeRunRequest, captured studio.CrewMaterial, material crew.SnapshotMaterial) (studio.RunManifest, error) {
	if _, fix := request.Material.Inputs["assignment"]; fix {
		return a.admitFix(ctx, q, b, request, captured)
	}
	if binding := b.ImplementationPrevious; binding != nil {
		return a.store.AdmitWorkContinuation(ctx, studio.AdmissionCommand{Lane: binding.Admission.Lane, Origin: studio.ExecutionOrigin{Kind: studio.OriginNodeRun, NodeRun: &request}, Crew: captured, Execution: b.Execution, ContextView: binding.Admission.ContextView, Budget: b.Budget})
	}
	room, err := a.store.CreateRoom(ctx, string(q.Project), "flow-room-"+string(q.Goal))
	if err != nil {
		return studio.RunManifest{}, err
	}
	lane, err := a.store.CreateLane(ctx, room, string(material.Agent.ID), fmt.Sprintf("%x", material.Contract.Digest), "flow-lane-"+q.RunID)
	if err != nil {
		return studio.RunManifest{}, err
	}
	command := studio.AdmissionCommand{Lane: lane, Origin: studio.ExecutionOrigin{Kind: studio.OriginNodeRun, NodeRun: &request}, Crew: captured, Execution: b.Execution, ContextView: b.ContextView, Budget: b.Budget}
	if request.FreshRecovery != nil {
		return a.store.AdmitFreshWork(ctx, command)
	}
	return a.store.Admit(ctx, command)
}

func (a *agentRuntime) settleAdmissionFailure(ctx context.Context, q flow.ExecutionRequest, cause error, settlement *claimSettlement) (flow.SettleReceipt, error) {
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	c := agentResultCommand(q)
	c.Class, c.EffectState = "parked", "settled"
	c.RemainingWork = "repair admission configuration"
	c.Reason = "admission_failed"
	receipt, err := settlement.settle(persist, a.root.flow, c)
	if err != nil {
		return receipt, err
	}
	return receipt, cause
}

func (a *agentRuntime) settleCrewConfigurationFailure(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, cause error, settlement *claimSettlement) (flow.SettleReceipt, error) {
	c := a.developmentFailureCommand(ctx, q, b.Development.Stage, agentResultCommand(q), cause)
	if c.EffectState == "settled" && ctx.Err() == nil && b.Crew.Revision != 0 {
		checkpoint, err := json.Marshal(flow.CrewConfigurationStop{Revision: b.Crew.Revision, Digest: [32]byte(b.Crew.ConfigDigest)})
		if err != nil {
			return flow.SettleReceipt{}, err
		}
		c.Reason, c.Checkpoint = "crew_configuration_required", checkpoint
		c.RemainingWork = "configure the current Crew Role route: " + cause.Error()
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	receipt, err := settlement.settle(persist, a.root.flow, c)
	return receipt, errors.Join(cause, err)
}
