package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func TestAbandonedLateResponseCannotExecuteTurn(t *testing.T) {
	ctx := context.Background()
	s, loop, reserve, executor, input, dispatch := abandonedLateToolResponse(t)
	agent := NewAgentExecutor(s, reserve)
	composer := codexCallComposer{recovering: true, agent: agent, http: executor, command: loop}
	assertAbandonedTurnFenced(t, ctx, s, loop, &composer, input, dispatch)
	assertReplacementAfterAbandon(t, ctx, s, loop, executor, &composer, input, dispatch)
}

func assertAbandonedTurnFenced(t *testing.T, ctx context.Context, s *Store, loop LoopCommand, composer *codexCallComposer, input InvocationRequest, dispatch string) {
	t.Helper()
	head, err := s.ContextHead(ctx, loop.Lane, loop.Run)
	if err != nil {
		t.Fatal(err)
	}
	if err := composer.prepare(ctx, &input); err != nil {
		t.Fatal(err)
	}
	if _, err := composer.dispatch(ctx, input); !errors.Is(err, errRecoveredSettledFailure) {
		t.Fatal("late response was accepted for replay", err)
	}
	if len(composer.mappings) != 0 {
		t.Fatal("late response mapping was retained", composer.mappings)
	}
	if _, err := s.ConsumeInvocationTurn(ctx, loop.Lane, loop.Run, dispatch); !errors.Is(err, errRecoveredSettledFailure) {
		t.Fatal("late response was accepted for direct consumption", err)
	}
	late, err := s.DispatchEvidence(ctx, loop.Lane, loop.Run, dispatch)
	if err != nil || late.OAuth == nil || late.OAuth.Result.Usage.Input.Value == nil || late.OAuth.Result.Usage.Output.Value == nil {
		t.Fatal("late response or usage evidence was lost", err)
	}
	var tools int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, loop.Run).Scan(&tools); err != nil || tools != 0 {
		t.Fatal("late Tool executed", tools, err)
	}
	after, err := s.ContextHead(ctx, loop.Lane, loop.Run)
	if err != nil || after.ID != head.ID {
		t.Fatal("late response advanced context", head.ID, after.ID, err)
	}
}

func assertReplacementAfterAbandon(t *testing.T, ctx context.Context, s *Store, loop LoopCommand, executor *CodexExecutor, composer *codexCallComposer, input InvocationRequest, abandoned string) {
	t.Helper()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if strings.Contains(string(body), "the answer") || strings.Contains(string(body), `"call_id":"c1"`) {
			t.Error("replacement imported abandoned response", string(body))
		}
		fmt.Fprint(w, nativeFinalStream())
	}))
	t.Cleanup(server.Close)
	executor.transport.endpoint = server.URL
	replacement := input
	replacement.ID = fmt.Sprintf("%s-inv-2", loop.Run)
	if err := composer.prepare(ctx, &replacement); err != nil {
		t.Fatal("replacement preparation", err)
	}
	replacementDispatch, err := composer.dispatch(ctx, replacement)
	if err != nil || calls != 1 || replacementDispatch == abandoned {
		t.Fatal("replacement dispatch", replacementDispatch, calls, err)
	}
	turn, err := s.ConsumeInvocationTurn(ctx, loop.Lane, loop.Run, replacementDispatch)
	if err != nil || turn.Output == nil {
		t.Fatal("replacement turn", turn.Output, err)
	}
}

func TestAbandonedLateResponseExcludedFromTokenEvidence(t *testing.T) {
	ctx := context.Background()
	s, loop, _, _, _, dispatch := abandonedLateToolResponse(t)
	observation, evidence, budget, invocation := abandonedTokenObservation(t, ctx, s, loop, dispatch)
	if len(evidence.Results) != 0 || len(evidence.ToolResults) != 0 {
		t.Fatal("abandoned response entered work evidence", evidence.Results, evidence.ToolResults)
	}
	if len(observation.Samples) != 1 || observation.Samples[0].Invocation != invocation || observation.Samples[0].Input != 3 || observation.Samples[0].Output != 7 {
		t.Fatal("actual usage sample was lost", observation.Samples)
	}
	if len(evidence.ModelRetryCharges) != 1 || evidence.ModelRetryCharges[0].Invocation != invocation || observation.Used == nil || *observation.Used < 10 {
		t.Fatal("retry accounting was lost", evidence.ModelRetryCharges, observation.Used)
	}
	expectedMeter := budgetplan.Digest(struct {
		Samples      []budgetplan.Sample
		RetryCharges []modelRetryCharge
		Used         *uint64
	}{observation.Samples, budget.workerRetryCharges(), observation.Used})
	if observation.Meter != expectedMeter {
		t.Fatal("meter lost sampled usage or retry charges")
	}
	assertLateUsageDimensions(t, budget, invocation)
}

func assertLateUsageDimensions(t *testing.T, budget BudgetSummary, invocation string) {
	t.Helper()
	for dimension, want := range map[string]uint64{"input": 3, "output": 7, "cache_read": 1, "reasoning": 2} {
		total := budget.InvocationMeterTotal(dimension)
		if total.Value == nil || *total.Value != want || len(total.Unknown) != 0 {
			t.Fatal("known late usage dimension lost", dimension, total)
		}
	}
	unknown := budget.InvocationMeterTotal("cache_write")
	if unknown.Value != nil || len(unknown.Unknown) != 1 || unknown.Unknown[0] != invocation {
		t.Fatal("unknown cache-write usage was lost", unknown)
	}
}

func abandonedTokenObservation(t *testing.T, ctx context.Context, s *Store, loop LoopCommand, dispatch string) (budgetplan.Observation, tokenWorkEvidence, BudgetSummary, string) {
	t.Helper()
	late, err := s.DispatchEvidence(ctx, loop.Lane, loop.Run, dispatch)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := s.tokenObservation(ctx, loop, &LoopResult{}, true)
	if err != nil {
		t.Fatal(err)
	}
	var evidence tokenWorkEvidence
	if err := json.Unmarshal(observation.Evidence, &evidence); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, loop.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var budget BudgetSummary
	if err := json.Unmarshal(raw, &budget); err != nil {
		t.Fatal(err)
	}
	return observation, evidence, budget, late.OAuth.Request.ID
}

func abandonedLateToolResponse(t *testing.T) (*Store, LoopCommand, ReservationPort, *CodexExecutor, InvocationRequest, string) {
	t.Helper()
	ctx := context.Background()
	s, loop, reserve := automaticRuntime(t, RotationContinuity)
	command := composeNativeRequest(t, s, loop, reserve)
	if _, _, err := s.beginLoop(ctx, loop); err != nil {
		t.Fatal(err)
	}
	wire, err := EncodeCodexInvocation(command.Request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, late, err := s.beginOAuthDispatch(ctx, command, wire)
	if err != nil {
		t.Fatal(err)
	}
	http := NewCodexExecutor(s, DispatchPort{
		Validate: func(context.Context, ReservationResult, CallExecutionClaim) error { return nil },
		ApplyAction: func(_ context.Context, action SettlementAction) (SettlementAck, error) {
			return SettlementAck{action.Reservation.ReservationID, action.Outcome, action.EvidenceRef, action.Reconcile}, nil
		},
	})
	if retried, err := http.retryCheckpointModelCall(ctx, loop.Lane, loop.Run, late.Dispatch); err != nil || !retried {
		t.Fatal("attempt was not abandoned", retried, err)
	}
	decoded, err := DecodeCodexInvocation(command.Request, []byte(lateUsageStream()))
	if err != nil {
		t.Fatal(err)
	}
	late.Status = 200
	if err := captureOAuthResponse(late.OAuth, decoded); err != nil {
		t.Fatal(err)
	}
	if err := s.saveDispatch(ctx, late); err != nil {
		t.Fatal(err)
	}
	if err := http.drainSettlement(ctx, loop.Run, late.Dispatch); err != nil {
		t.Fatal(err)
	}
	return s, loop, reserve, http, command.Request, late.Dispatch
}

func lateUsageStream() string {
	return strings.Replace(codecStream(), `"input_tokens":3,"output_tokens":7`, `"input_tokens":3,"output_tokens":7,"input_tokens_details":{"cached_tokens":1},"output_tokens_details":{"reasoning_tokens":2}`, 1)
}
