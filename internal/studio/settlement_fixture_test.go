package studio

import "context"

// Existing transport fixtures expose the received response to their assertions;
// the production port returns actual Flow receipts through ApplyAction.
type fixtureDispatchPort struct {
	Validate         func(context.Context, ReservationResult) error
	AuthorizeFailure func(context.Context, FailureAdmission) error
	Settle           func(context.Context, ReservationResult, DispatchEvidence) error
	ApplyAction      func(context.Context, SettlementAction) (SettlementAck, error)
}

func newTestCodexExecutor(s *Store, port fixtureDispatchPort) *CodexExecutor {
	e := NewCodexExecutor(s, DispatchPort{Validate: func(ctx context.Context, r ReservationResult, _ CallExecutionClaim) error {
		if port.Validate == nil {
			return nil
		}
		return port.Validate(ctx, r)
	}, AuthorizeFailure: port.AuthorizeFailure, ApplyAction: port.ApplyAction})
	if e.port.ApplyAction == nil {
		setTestSettlement(e, port.Settle)
	}
	return e
}
func setTestSettlement(e *CodexExecutor, settle func(context.Context, ReservationResult, DispatchEvidence) error) {
	e.port.ApplyAction = func(ctx context.Context, a SettlementAction) (SettlementAck, error) {
		if !a.Reconcile && settle != nil {
			m, err := e.store.RunManifest(ctx, a.Reservation.Binding.Project, AgentRunID(a.Reservation.Binding.AgentRun))
			if err != nil {
				return SettlementAck{}, err
			}
			out, err := e.store.DispatchEvidence(ctx, m.Admission.Lane, m.ID, a.Reservation.Binding.Dispatch)
			if err != nil {
				view, viewErr := e.store.ContextHead(ctx, m.Admission.Lane, m.ID)
				if viewErr != nil || view.Rejected == nil {
					return SettlementAck{}, err
				}
				out = contextRejectionEvidence(view)
			}
			if err := settle(ctx, a.Reservation, out); err != nil {
				return SettlementAck{}, err
			}
		}
		return SettlementAck{a.Reservation.ReservationID, a.Outcome, a.EvidenceRef, a.Reconcile}, nil
	}
}
