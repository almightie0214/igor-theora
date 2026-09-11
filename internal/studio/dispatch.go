package studio

import "context"

// DispatchPort is trusted Bridge composition: Validate must check the current
// Flow reservation/epoch/token and Settle must issue an idempotent Flow command.
// Neither callback is accepted from model input. Unknown effects retain the hold.
type DispatchPort struct {
	ApplyAction      func(context.Context, SettlementAction) (SettlementAck, error)
	AuthorizeFailure func(context.Context, FailureAdmission) error
	Validate         func(context.Context, ReservationResult, CallExecutionClaim) error
}
