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
		ReconcileQuota: func(ctx context.Context, reservation studio.ReservationResult, observation studio.QuotaSettlementObservation) error {
			receipt, err := flowReservation(reservation)
			if err != nil {
				return err
			}
			_, err = root.ReconcileCall(ctx, flow.SettleCallCommand{CommandID: "quota-settle-" + observation.Dispatch, Reservation: receipt, Outcome: flow.CallTerminated, EvidenceRef: observation.EvidenceReference})
			return err
		},
		AuthorizeFailure: callFailureAuthorizer(root),
		Validate: func(ctx context.Context, r studio.ReservationResult) error {
			receipt, err := flowReservation(r)
			if err != nil {
				return err
			}
			return root.ValidateCallDispatch(ctx, receipt)
		},
		Settle: func(ctx context.Context, r studio.ReservationResult, e studio.DispatchEvidence) error {
			receipt, err := flowReservation(r)
			if err != nil {
				return err
			}
			outcome := dispatchOutcome(e)
			_, err = root.SettleCall(ctx, flow.SettleCallCommand{CommandID: "http-settle-" + r.Binding.Dispatch, Reservation: receipt, Outcome: outcome, EvidenceRef: "studio-dispatch:" + r.Binding.Dispatch})
			return err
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
		b.Epoch, b.ClaimToken = origin.Epoch, origin.ClaimToken
		current := flow.ReserveCallCommand{Project: flow.ProjectKey(b.Project), RunID: b.RunID, ClaimToken: b.ClaimToken, Epoch: b.Epoch, AgentRun: b.AgentRun, Invocation: b.Invocation, Dispatch: b.Dispatch, Route: flow.CallRoute(b.Route)}
		return root.AuthorizeCallContinuation(ctx, flow.CallContinuationCommand{Current: current, Previous: previous, UsageSettled: c.UsageSettled, QuotaAvailable: c.QuotaAvailable})
	}
}
