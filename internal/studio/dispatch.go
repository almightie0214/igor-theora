package studio

import "context"

// DispatchPort is trusted Bridge composition: Validate must check the current
// Flow reservation/epoch/token and Settle must issue an idempotent Flow command.
// Neither callback is accepted from model input. Unknown effects retain the hold.
type DispatchPort struct {
	AuthorizeFailure func(context.Context, FailureAdmission) error
	Validate         func(context.Context, ReservationResult) error
	Settle           func(context.Context, ReservationResult, DispatchEvidence) error
}
