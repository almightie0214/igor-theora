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
	if e.Output.Outcome == studio.Completed || e.Output.Outcome == studio.OutputLimit || e.Output.Outcome == studio.Refused {
		return flow.CallTerminated
	}
	return flow.CallEffectUnknown
}

// Failure authorization stays nil (fail closed) until a trusted reconciliation
// command proves cooldown, repaired credentials and cumulative usage clearance.
func agentDispatchPort(root flow.Root) studio.DispatchPort {
	return studio.DispatchPort{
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
