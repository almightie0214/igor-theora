package bridge

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func gateOperationCommand(source flow.ExecutionOperationSource, b AgentBinding) (studio.GateOperationCommand, error) {
	var c studio.GateOperationCommand
	d := b.Development
	if d == nil || d.Stage != flow.DevelopmentGate || d.GitRepository != source.Operation.Key {
		return c, studio.ErrConflict
	}
	var prepared PreparationArtifact
	if err := developmentInput(source.Material, "preparation", &prepared); err != nil {
		return c, err
	}
	if prepared.Candidate == nil || prepared.Conflict != nil {
		return c, studio.ErrConflict
	}
	scratch := d.Gate.Execution.Scratch
	if scratch == "" {
		var err error
		scratch, err = studio.PlanScratch(b.Execution.Scratch, source.Request.RunID)
		if err != nil {
			return c, err
		}
	}
	return studio.GateOperationCommand{Project: string(source.Request.Project), Repository: d.GitRepository, Scratch: scratch, GoExecutable: d.Gate.GoExecutable, Candidate: studio.CandidateReference(*prepared.Candidate)}, nil
}

func (a *agentRuntime) reconcileGateOperation(ctx context.Context, source flow.ExecutionOperationSource, b AgentBinding) error {
	if b.Development == nil {
		return nil
	}
	c, err := gateOperationCommand(source, b)
	if err != nil {
		return err
	}
	observed, err := studio.ObserveGateOperation(ctx, c)
	if err != nil || observed.Receipt == nil || !observed.EffectsSettled {
		return err
	}
	if observed.Receipt.Outcome != studio.StructuralGateOperationalFailure {
		return a.acceptCompletedGateResult(ctx, source, observed)
	}
	return a.confirmOwnerOperation(ctx, source, observed.Reference.Digest)
}

func (a *agentRuntime) acceptCompletedGateResult(ctx context.Context, source flow.ExecutionOperationSource, observed studio.GateOperationObservation) error {
	learning, err := a.developmentLearningCandidates(ctx, source.Operation.Key, source.Material)
	if err != nil {
		return err
	}
	result, err := developmentGateResult(source.Request, observed.Reference, *observed.Receipt, learning)
	if err != nil {
		return err
	}
	_, err = a.root.flow.AcceptExecutionOperationResult(ctx, source, observed.Reference.Digest, result, "")
	return err
}

// Receipt replay precedes process approval and operation reservation. It does
// not mint either capability; the current Flow claim only consumes owner facts.
func (a *agentRuntime) replayGateOperation(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (studio.GateOperationObservation, bool, error) {
	source, err := a.root.flow.ReadExecutionOperationSource(ctx, q.Project, q.RunID, "gate")
	if errors.Is(err, sql.ErrNoRows) {
		return studio.GateOperationObservation{}, false, nil
	}
	if err != nil {
		return studio.GateOperationObservation{}, true, err
	}
	if source.Operation.State != "settled" {
		return studio.GateOperationObservation{}, true, flow.ErrOperationReplayed
	}
	c, err := gateOperationCommand(source, b)
	if err != nil {
		return studio.GateOperationObservation{}, true, err
	}
	observed, err := studio.ObserveGateOperation(ctx, c)
	if err != nil || observed.Receipt == nil || !observed.EffectsSettled {
		return observed, true, errors.Join(studio.ErrConflict, err)
	}
	return observed, true, nil
}

func (a *agentRuntime) reconcileStoppedOwnerGates(ctx context.Context, project flow.ProjectKey, binding operationBinding) error {
	sources, err := a.root.flow.QueryOwnerGateSources(ctx, project)
	if err != nil {
		return err
	}
	for _, source := range sources {
		if err := a.consumeStoppedGate(ctx, source, binding); err != nil && !ownerOperationBlocked(err) {
			return err
		}
	}
	return nil
}

func (a *agentRuntime) consumeStoppedGate(ctx context.Context, source flow.OwnerGateSource, binding operationBinding) error {
	q := source.Request
	c := flow.ContinueOwnerGateCommand{Project: q.Project, CommandID: fmt.Sprintf("owner-gate-%s-%x", q.RunID, source.ResultDigest), SourceRun: q.RunID, ExpectedWorkflowRun: source.WorkflowRun, ResultDigest: source.ResultDigest, StartCommand: source.StartCommand}
	op, err := a.root.flow.ReadExecutionOperationSource(ctx, q.Project, q.RunID, "gate")
	if errors.Is(err, sql.ErrNoRows) {
		c.Outcome = "not_started"
	} else {
		if err != nil {
			return err
		}
		b, err := binding(ctx, op)
		if err != nil || b.Development == nil {
			return err
		}
		command, err := gateOperationCommand(op, b)
		if err != nil {
			return err
		}
		observed, err := studio.ObserveGateOperation(ctx, command)
		if err != nil {
			return err
		}
		if observed.Receipt == nil {
			if observed.Intent != nil {
				return flow.ErrIntegrationReconciliationRequired
			}
			// Current owner absence is only one prerequisite. Flow must also
			// authenticate its original typed no-start result and settled operation;
			// no physical receipt or successful Gate is invented at this boundary.
			c.Outcome = "not_started"
			_, err = a.root.flow.ContinueOwnerGate(ctx, c)
			return err
		}
		if !observed.EffectsSettled {
			return flow.ErrIntegrationReconciliationRequired
		}
		if observed.Receipt.Outcome != studio.StructuralGateOperationalFailure {
			return a.acceptCompletedGateResult(ctx, op, observed)
		}
		if err = a.confirmOwnerOperation(ctx, op, observed.Reference.Digest); err != nil {
			return err
		}
		c.ReceiptDigest, c.Gate = observed.Reference.Digest, flow.ReviewGateReference(observed.Reference)
		c.Outcome, c.Cancelled = string(observed.Receipt.Outcome), observed.Cancelled
	}
	_, err = a.root.flow.ContinueOwnerGate(ctx, c)
	return err
}
