package studio

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func TestTokenGrantErrorUsesReceiptBackedWaits(t *testing.T) {
	used := uint64(1)
	request := budgetplan.Request{
		Allocation:  budgetplan.Allocation{Policy: budgetplan.Policy{Reference: "policy", Supervisor: "supervisor"}},
		Observation: budgetplan.Observation{Account: "account", Run: "run", Meter: "meter", Work: "work", Used: &used},
	}
	request.ID = request.Identity()
	assessment := budgetplan.Assessment{Request: request.ID, State: "advancing", Evidence: []string{"checkpoint"}, Plan: "continue", Remaining: []budgetplan.WorkEstimate{{Work: "continue", Basis: "checkpoint", Calls: 1, InputPerCall: 1}}, MarginBasis: "none", Assumptions: "fixture", Confidence: "high"}
	expected, err := budgetplan.Decide(request, assessment)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		cause      error
		allocation budgetplan.Allocation
		wantWait   bool
	}{
		{name: "committed_reply_lost", cause: errors.New("reply lost"), allocation: expected.Allocation, wantWait: true},
		{name: "caller_cancelled", cause: context.Canceled, allocation: request.Allocation, wantWait: true},
		{name: "invalid", cause: budgetplan.ErrInvalid, allocation: expected.Allocation},
		{name: "ceiling", cause: budgetplan.ErrCeiling, allocation: expected.Allocation},
		{name: "conflict", cause: ErrConflict, allocation: expected.Allocation},
		{name: "unavailable", cause: ErrUnavailable, allocation: expected.Allocation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command := LoopCommand{AllocationPort: &TokenAllocationPort{Read: func(context.Context, string, budgetplan.Policy) (budgetplan.Allocation, error) {
				return tc.allocation, nil
			}}}
			got := tokenGrantError(t.Context(), command, request, assessment, tc.cause)
			waiting := len(tokenWaitReasons(got)) == 1
			if waiting != tc.wantWait || !errors.Is(got, tc.cause) {
				t.Fatalf("waiting=%t cause=%v", waiting, got)
			}
		})
	}
}

func TestRecoveryWaitReasonsKeepOwnerGuidance(t *testing.T) {
	for _, tc := range []struct {
		reason, action, wake string
		automatic            bool
	}{
		{reason: tokenUsageReconciliationWait, action: "confirm_original_usage", wake: "usage_receipt_changed", automatic: true},
		{reason: tokenUsageOwnerDecisionWait, action: "review_call_recovery_decision", wake: "operator_action"},
		{reason: tokenAllocationReconciliationWait, action: "reconcile_allocation_then_restart_execution", wake: "operator_action"},
		{reason: tokenAssessmentPersistenceWait, action: "restore_persistence_then_restart_execution", wake: "operator_action"},
		{reason: modelRetryPersistenceWait, action: "restore_persistence_then_restart_execution", wake: "operator_action"},
	} {
		observation := executionWaitObservation("run", "phase", 1, []string{tc.reason})
		if observation.Cause != tc.reason || observation.NextAction != tc.action || observation.Wake.Kind != tc.wake || observation.Wake.Automatic != tc.automatic || observation.InvestigationRequired {
			t.Fatal(observation)
		}
	}
}

func TestModelRetryRecoveryErrorPreservesNonPersistenceCauses(t *testing.T) {
	if got := modelRetryRecoveryError(ErrConflict); !errors.Is(got, ErrConflict) || len(toolWaitReasons(got)) != 0 {
		t.Fatal(got)
	}
	persisted := &modelRetryPersistenceError{cause: errors.New("receipt write failed")}
	got := modelRetryRecoveryError(persisted)
	if !errors.Is(got, persisted) || len(toolWaitReasons(got)) != 1 || toolWaitReasons(got)[0] != modelRetryPersistenceWait {
		t.Fatal(got)
	}
}

func TestPersistenceWaitsRequireTransactionBoundary(t *testing.T) {
	for _, classify := range []func(error) error{tokenPersistenceBoundary, modelRetryPersistenceBoundary} {
		if got := classify(ErrConflict); !errors.Is(got, ErrConflict) {
			t.Fatal(got)
		}
		boundary := transactionBoundary(errors.New("commit outcome unavailable"))
		if got := classify(boundary); errors.Is(got, ErrConflict) || got == boundary {
			t.Fatal("transaction boundary was not classified", got)
		}
	}
}
