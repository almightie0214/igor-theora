package bridge

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// selectionReservationPort translates opaque contracts without giving Studio
// access to Flow tables. No HTTP transport or retry lifecycle is installed here.
func selectionReservationPort(root flow.Root) studio.ReservationPort {
	return studio.ReservationPort{
		Guard: func(ctx context.Context, claim studio.CallExecutionClaim, apply func() error) error {
			return root.WithExecutionClaim(ctx, flowExecutionClaim(claim), apply)
		},
		AuthorizeFailure: callFailureAuthorizer(root),
		CurrentOrigin: func(ctx context.Context, n studio.NodeRunRequest) (studio.CallBinding, error) {
			b, err := root.CurrentCallOrigin(ctx, flow.ProjectKey(n.Project), n.RunID)
			return studio.CallBinding{Project: string(b.Project), RunID: b.RunID, ClaimToken: b.ClaimToken, Epoch: b.Epoch}, err
		},
		Availability: func(ctx context.Context, route studio.SelectionRoute) (studio.SelectionCapacity, error) {
			out, err := root.CallAvailability(ctx, flow.CallRoute(route))
			return studio.SelectionCapacity(out), err
		},
		Reserve: func(ctx context.Context, binding studio.CallBinding, claim studio.CallExecutionClaim) (studio.ReservationResult, error) {
			c := flow.ReserveCallCommand{Project: flow.ProjectKey(binding.Project), CommandID: binding.CommandID, RunID: binding.RunID, ClaimToken: binding.ClaimToken, Epoch: binding.Epoch, AgentRun: binding.AgentRun, Invocation: binding.Invocation, Dispatch: binding.Dispatch, Route: flow.CallRoute(binding.Route)}
			out, err := root.ReserveCall(ctx, c, flowExecutionClaim(claim))
			if errors.Is(err, flow.ErrCallSettlement) {
				return studio.ReservationResult{Binding: binding, Reason: "settlement_confirmation_required"}, nil
			}
			b := out.Binding
			result := studio.ReservationResult{ReservationID: out.ReservationID, Reason: out.Reason, Binding: studio.CallBinding{Project: string(b.Project), CommandID: b.CommandID, RunID: b.RunID, ClaimToken: b.ClaimToken, Epoch: b.Epoch, AgentRun: b.AgentRun, Invocation: b.Invocation, Dispatch: b.Dispatch, Route: studio.SelectionRoute(b.Route)}}
			return result, err
		},
	}
}

func flowExecutionClaim(c studio.CallExecutionClaim) flow.ExecutionClaim {
	return flow.ExecutionClaim{Project: flow.ProjectKey(c.Project), RunID: c.RunID, Epoch: c.Epoch, ClaimToken: c.ClaimToken}
}
