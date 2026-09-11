package bridge

import (
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func flowReservation(r studio.ReservationResult) (flow.CallReservationReceipt, error) {
	raw, err := json.Marshal(r)
	if err != nil {
		return flow.CallReservationReceipt{}, err
	}
	var out flow.CallReservationReceipt
	err = json.Unmarshal(raw, &out)
	return out, err
}

func dispatchOutcome(e studio.DispatchEvidence) flow.CallOutcome {
	if e.OAuth != nil {
		if e.OAuth.NoDispatch {
			return flow.CallNotDispatched
		}
		if e.OAuth.Result.Terminal.Effect == "ended" {
			return flow.CallTerminated
		}
		return flow.CallEffectUnknown
	}
	return flow.CallEffectUnknown
}

// Failure continuation consumes both Studio facts and Flow settlement authority.
func agentDispatchPort(root flow.Root) studio.DispatchPort {
	return studio.DispatchPort{
		ApplyAction: func(ctx context.Context, action studio.SettlementAction) (studio.SettlementAck, error) {
			receipt, err := flowReservation(action.Reservation)
			if err != nil {
				return studio.SettlementAck{}, err
			}
			command := flow.SettleCallCommand{CommandID: action.ID, Reservation: receipt, Outcome: flow.CallOutcome(action.Outcome), EvidenceRef: action.EvidenceRef}
			var ack flow.CallSettlementReceipt
			if action.Reconcile {
				ack, err = root.ReconcileCall(ctx, command)
			} else {
				ack, err = root.SettleCall(ctx, command)
			}
			return studio.SettlementAck{ReservationID: ack.ReservationID, Outcome: string(ack.Outcome), EvidenceRef: ack.EvidenceRef, Reconciled: ack.Reconciled}, err
		},
		AuthorizeFailure: callFailureAuthorizer(root),
		Validate: func(ctx context.Context, r studio.ReservationResult, claim studio.CallExecutionClaim) error {
			receipt, err := flowReservation(r)
			if err != nil {
				return err
			}
			return root.ValidateCallDispatch(ctx, receipt, flowExecutionClaim(claim))
		},
	}
}

func callFailureAuthorizer(root flow.Root) func(context.Context, studio.FailureAdmission) error {
	return func(ctx context.Context, c studio.FailureAdmission) error {
		previous, err := flowReservation(c.Previous.Reservation)
		if err != nil {
			return err
		}
		b := c.Current
		origin, err := root.CurrentCallOrigin(ctx, flow.ProjectKey(b.Project), b.RunID)
		if err != nil {
			return err
		}
		if b.Epoch != origin.Epoch || b.ClaimToken != origin.ClaimToken {
			return studio.ErrConflict
		}
		current := flow.ReserveCallCommand{Project: flow.ProjectKey(b.Project), RunID: b.RunID, ClaimToken: b.ClaimToken, Epoch: b.Epoch, AgentRun: b.AgentRun, Invocation: b.Invocation, Dispatch: b.Dispatch, Route: flow.CallRoute(b.Route)}
		return root.AuthorizeCallContinuation(ctx, flow.CallContinuationCommand{Current: current, Previous: previous, UsageSettled: c.UsageSettled, QuotaAvailable: c.QuotaAvailable})
	}
}
