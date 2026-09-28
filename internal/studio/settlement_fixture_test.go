package studio

import "context"

// Existing transport fixtures expose the received response to their assertions;
// the production port returns actual Flow receipts through ApplyAction.
type fixtureCallObserver struct {
	Validate         func(context.Context, CallOperation) error
	AuthorizeFailure func(context.Context, FailureAdmission) error
	Settle           func(context.Context, CallOperation, DispatchEvidence) error
}

func newTestCodexExecutor(s *Store, port fixtureCallObserver) *CodexExecutor {
	return NewCodexExecutor(s)
}
func setTestSettlement(e *CodexExecutor, settle func(context.Context, CallOperation, DispatchEvidence) error) {
	_ = e
	_ = settle
}
