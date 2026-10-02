package studio

import (
	"context"
	"errors"
	"testing"
)

// The transport fixture must use a sendable budget. A hard token cap cannot
// manufacture a post-send uncertainty wait: current OAuth profiles reject it
// before sending because they cannot enforce a remote output bound.
func TestTaskInputUnknownDispatchBudgetBoundary(t *testing.T) {
	request := InvocationRequest{ID: "unknown-input-call", Scope: InvocationScope{Provider: "openai", Principal: "principal", Model: "model", Protocol: CodexProtocol}}
	out := DispatchEvidence{Invocation: &InvocationDispatchEvidence{Request: request}}
	out.Context.EstimatedInputTokens = 10
	out.Context.ReserveTokens = 20
	budget := BudgetSummary{}
	if reason := budget.InvocationBudgetStop(request); reason != "" {
		t.Fatal("unlimited invocation unexpectedly refused", reason)
	}
	decision := decideCheckpointRecovery(budget, out, CodexRecoveryCapabilities())
	if decision.Action != "abandon_and_retry" || decision.Charge.Invocation != request.ID || decision.Charge.Tokens != 30 {
		t.Fatal("unlimited unknown attempt lost explicit retry charge", decision)
	}
	budget.Limits.InputTokens = &BudgetLimit{Value: 1000000, Source: "fixture-policy", Principal: "operator", Reason: "explicit cap"}
	if reason := budget.InvocationBudgetStop(request); reason != "token_limit" {
		t.Fatal("unsupported hard cap admitted a send", reason)
	}
	decision = decideCheckpointRecovery(budget, out, CodexRecoveryCapabilities())
	if decision.Action != "wait_for_policy" || decision.Reason != "budget_uncertainty" || decision.Charge.Tokens != 0 {
		t.Fatal("capped unknown attempt improperly abandoned", decision)
	}
}

// The returned projection reports interruption on caller cancellation while the
// durable owner retains a resumable wait, rather than recording a terminal result.
func TestTaskInputUnknownCancellationProjectionKeepsDurableWait(t *testing.T) {
	s, command, result, _, request := unknownTaskOwnerFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.suspendLoop(ctx, command, request, &result, context.Canceled); !errors.Is(err, ErrRunWaiting) {
		t.Fatal(err)
	}
	if result.Outcome != "waiting" {
		t.Fatal("owner did not first establish its wait", result)
	}
	if err := NewAgentExecutor(s, ExecutionAuthority{}).finishAgentLoop(ctx, command, &result); err != nil {
		t.Fatal(err)
	}
	if result.Outcome != "interrupted" || result.Budget == nil || runBudgetSettled(*result.Budget) {
		t.Fatal("caller projection sealed or settled the unknown attempt", result)
	}
	assertUnknownTaskRecoveryWait(t, s, command.Run, 0)
}
