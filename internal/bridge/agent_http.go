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
			outcome := flow.CallEffectUnknown
			switch e.Output.Outcome {
			case studio.Completed, studio.OutputLimit, studio.Refused:
				outcome = flow.CallTerminated
			}
			_, err = root.SettleCall(ctx, flow.SettleCallCommand{CommandID: "http-settle-" + r.Binding.Dispatch, Reservation: receipt, Outcome: outcome, EvidenceRef: "studio-dispatch:" + r.Binding.Dispatch})
			return err
		},
	}
}
