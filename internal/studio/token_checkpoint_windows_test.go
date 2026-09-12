package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

type tokenCheckpointCase struct {
	name                 string
	initial              uint64
	unknown              bool
	state                string
	workers, assessments int
}

func TestTokenCheckpointBoundaries(t *testing.T) {
	for _, tc := range []tokenCheckpointCase{
		{"below", 30, false, "", 2, 1},
		{"equal", 20, false, "", 2, 1},
		{"complete-after-overrun", 10, false, "complete", 2, 2},
		{"recovery-before-next-call", 8, false, "recovery_required", 1, 2},
		{"submitted-recovery", 10, false, "recovery_required", 2, 2},
		{"submitted-recovery-reopen", 10, false, "recovery_required", 2, 2},
		{"submitted-complete-reopen", 10, false, "complete", 2, 2},
		{"submitted-advancing", 10, false, "advancing", 3, 2},
		{"submitted-repeated-error", 10, false, "repeated_error", 3, 2},
		{"submitted-repeated-error-reopen", 10, false, "repeated_error", 3, 2},
		{"unknown-before-next-call", 8, true, "", 1, 1},
		{"step-cap-at-final", 10, false, "", 2, 1},
		{"cached-assessment-at-step-cap-reopen", 10, false, "complete", 2, 2},
		{"cached-response-at-step-cap-reopen", 10, false, "complete", 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) { testTokenCheckpoint(t, tc) })
	}
}

func testTokenCheckpoint(t *testing.T, tc tokenCheckpointCase) {
	t.Helper()
	s, c, reserve := configuredProductionRoute(t, false, func(c *AdmissionCommand, r *admittedRoute) {
		tokenPolicyFixture(t, c, r)
		if tc.name == "step-cap-at-final" {
			c.Budget.MaxSteps = &BudgetLimit{Value: 3, Source: "fixture", Principal: "operator", Reason: "bounded call probe"}
		}
		if strings.HasPrefix(tc.name, "cached-") {
			c.Budget.MaxSteps = &BudgetLimit{Value: 4, Source: "fixture", Principal: "operator", Reason: "bounded cached assessment probe"}
		}
	})
	ledger := tokenCheckpointLedger{fault: tokenCheckpointFault(tc.name)}
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 2}, AllocationPort: &TokenAllocationPort{
		Read: ledger.read, Grant: ledger.grant,
	}}
	workers, assessments := 0, 0
	originalStore := s
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, supervisor := readTokenRequest(r)
		if supervisor {
			assessments++
			injectTokenResponseFault(t, originalStore, tc.name, assessments)
			a := checkpointAssessment(request, tc, assessments)
			fmt.Fprint(w, tokenAssessmentStream(a))
			return
		}
		workers++
		stream := nativeFinalStream()
		if workers == 1 {
			stream = codecStream()
		}
		if tc.unknown {
			stream = strings.ReplaceAll(stream, `"input_tokens":3,`, "")
		}
		fmt.Fprint(w, stream)
	}))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	httpExecutor.transport.endpoint = server.URL
	result, err := NewAgentExecutor(s, reserve).ExecuteCodex(context.Background(), command, httpExecutor)
	if strings.HasSuffix(tc.name, "reopen") {
		if !errors.Is(err, ErrRunWaiting) {
			t.Fatal("expected lost grant response", err)
		}
		if tc.name == "cached-response-at-step-cap-reopen" {
			if _, err := s.db.Exec(`DROP TRIGGER fixture_token_result_fault`); err != nil {
				t.Fatal(err)
			}
		}
		s, err = OpenStore(context.Background(), s.db)
		if err != nil {
			t.Fatal(err)
		}
		httpExecutor.store = s
		result, err = NewAgentExecutor(s, reserve).ExecuteCodex(context.Background(), command, httpExecutor)
	}
	assertTokenCheckpointOutcome(t, tc, result, err, workers, assessments, ledger.grants)
	if strings.HasPrefix(tc.name, "cached-") && result.Outcome != "completed" {
		t.Fatal("cached assessment blocked", result.Outcome)
	}
	if tc.workers == 3 {
		assertTokenSubmissionContinuation(t, s, c, tc)
	}
}

type tokenCheckpointLedger struct {
	allocation budgetplan.Allocation
	grants     []budgetplan.Grant
	fault      string
	faulted    bool
}

func tokenCheckpointFault(name string) string {
	if name == "cached-assessment-at-step-cap-reopen" {
		return "before"
	}
	if name == "cached-response-at-step-cap-reopen" {
		return ""
	}
	if strings.HasSuffix(name, "reopen") {
		return "after"
	}
	return ""
}

func (l *tokenCheckpointLedger) read(_ context.Context, _ string, policy budgetplan.Policy) (budgetplan.Allocation, error) {
	l.allocation.Policy = policy
	return l.allocation, nil
}

func (l *tokenCheckpointLedger) grant(_ context.Context, request budgetplan.Request, assessment budgetplan.Assessment, guard func(func() error) error) (budgetplan.Grant, error) {
	if l.fault == "before" && len(l.grants) == 1 && !l.faulted {
		l.faulted = true
		return budgetplan.Grant{}, errors.New("fixture: interruption before Flow grant")
	}
	var out budgetplan.Grant
	err := guard(func() error { var err error; out, err = budgetplan.Decide(request, assessment); return err })
	if err != nil {
		return out, err
	}
	l.allocation = out.Allocation
	l.grants = append(l.grants, out)
	if l.fault == "after" && len(l.grants) == 2 && !l.faulted {
		l.faulted = true
		return budgetplan.Grant{}, errors.New("fixture: Flow grant reply lost")
	}
	return out, nil
}

func injectTokenResponseFault(t *testing.T, s *Store, name string, ordinal int) {
	t.Helper()
	if name != "cached-response-at-step-cap-reopen" || ordinal != 2 {
		return
	}
	_, err := s.db.Exec(`CREATE TRIGGER fixture_token_result_fault BEFORE INSERT ON studio_token_results BEGIN SELECT RAISE(ABORT,'fixture response persisted before assessment interruption'); END`)
	if err != nil {
		t.Error(err)
	}
}

func assertTokenCheckpointOutcome(t *testing.T, tc tokenCheckpointCase, result LoopResult, err error, workers, assessments int, grants []budgetplan.Grant) {
	t.Helper()
	if tc.unknown {
		if !errors.Is(err, ErrRunWaiting) || result.Outcome != "waiting" {
			t.Fatal(result.Outcome, err)
		}
	} else if err != nil {
		t.Fatal(result.Outcome, err)
	}
	if workers != tc.workers || assessments != tc.assessments || len(grants) != tc.assessments {
		t.Fatal(workers, assessments, len(grants), result.Outcome)
	}
	if len(grants) > 1 && (tc.state == "complete" || tc.state == "recovery_required") && grants[1].Added != 0 {
		t.Fatal("terminal decision allocated execution tokens", grants[1])
	}
	if tc.state == "recovery_required" {
		assertTokenStop(t, result, "token_supervision_recovery_required")
	}
	if tc.name == "step-cap-at-final" {
		assertTokenStop(t, result, "step_limit")
	}
}

func assertTokenStop(t *testing.T, result LoopResult, reason string) {
	t.Helper()
	if result.Budget.Reason != reason || result.Output != nil || result.Outcome != "budget_exhausted" {
		t.Fatal(result.Outcome, result.Budget.Reason, result.Output)
	}
}

func assertTokenSubmissionContinuation(t *testing.T, s *Store, c CodexDispatchCommand, tc tokenCheckpointCase) {
	t.Helper()
	evidence, err := s.DispatchEvidence(context.Background(), c.Lane, c.Run, string(c.Run)+"-inv-3-http")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(evidence.OAuth.Request)
	if !strings.Contains(string(raw), "remaining verification") {
		t.Fatal("unfinished-work plan absent from next worker request")
	}
	if tc.state == "repeated_error" && !strings.Contains(string(raw), "inspect the failing assertion") {
		t.Fatal("correction absent from continuation")
	}
}

func checkpointAssessment(r budgetplan.Request, tc tokenCheckpointCase, ordinal int) budgetplan.Assessment {
	a := budgetplan.Assessment{Request: r.ID, State: "advancing", Evidence: []string{"task"}, Plan: "review", Remaining: []budgetplan.WorkEstimate{{Work: "review", Basis: "review fixture", Calls: 1, InputPerCall: tc.initial}}, MarginBasis: "no extra margin", Assumptions: "fixture", Confidence: "medium"}
	if ordinal > 1 {
		a.State = tc.state
		if tc.state == "complete" || tc.state == "recovery_required" {
			a.Remaining, a.Recovery = nil, "reconstruct damaged context from checkpoint and persisted source"
		} else {
			a.Plan = "remaining verification"
			a.Remaining = []budgetplan.WorkEstimate{{Work: "verify", Basis: "unfinished assertions", Calls: 1, InputPerCall: 100}}
			if tc.state == "repeated_error" {
				a.Correction = "inspect the failing assertion instead of resubmitting the same result"
			}
		}
	}
	return a
}

func TestTokenGrantRejectsChangedWorkDuringAssessment(t *testing.T) {
	s, dispatch, _ := configuredProductionRoute(t, false, func(c *AdmissionCommand, r *admittedRoute) { tokenPolicyFixture(t, c, r) })
	c := LoopCommand{Lane: dispatch.Lane, Run: dispatch.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 2}}
	r, fresh, err := s.beginLoop(context.Background(), c)
	if err != nil || !fresh {
		t.Fatal(err)
	}
	grants := 0
	c.AllocationPort = &TokenAllocationPort{
		Read: func(_ context.Context, _ string, p budgetplan.Policy) (budgetplan.Allocation, error) {
			return budgetplan.Allocation{Policy: p}, nil
		},
		Grant: func(_ context.Context, _ budgetplan.Request, _ budgetplan.Assessment, guard func(func() error) error) (budgetplan.Grant, error) {
			return budgetplan.Grant{}, guard(func() error { grants++; return nil })
		},
	}
	c.conductor = func(_ context.Context, request budgetplan.Request) (budgetplan.Assessment, error) {
		r.Progress = ProgressCheckpoint{Step: 1, Report: "new evidence while assessment was running"}
		return checkpointAssessment(request, tokenCheckpointCase{initial: 100}, 1), nil
	}
	_, err = NewAgentExecutor(s, ReservationPort{}).superviseTokens(context.Background(), c, &InvocationRequest{}, &r)
	if !errors.Is(err, budgetplan.ErrStale) || grants != 0 {
		t.Fatal(grants, err)
	}
}

func TestTokenActualUsageInclusionsAndSupervisorIsolation(t *testing.T) {
	var b BudgetSummary
	request := invocationFixture()
	u, err := decodeCodexUsage(json.RawMessage(`{"input_tokens":100,"output_tokens":20,"input_tokens_details":{"cached_tokens":90},"output_tokens_details":{"reasoning_tokens":10}}`))
	if err != nil {
		t.Fatal(err)
	}
	output := uint64(20)
	b.InvocationMeters = []InvocationMeterReceipt{{Invocation: "worker", Scope: request.Scope, Usage: u}, {Purpose: "token_supervision", Invocation: "supervisor", Scope: request.Scope, Usage: u}}
	used, samples, err := tokenUsage(b)
	if err != nil || *used != 120 || len(samples) != 1 {
		raw, _ := json.Marshal(u)
		t.Fatal(string(raw), used, err)
	}
	b.InvocationMeters[0].Usage.Output.Value = nil
	if _, _, err := tokenUsage(b); !errors.Is(err, budgetplan.ErrUnknown) {
		t.Fatal(err)
	}
	b.InvocationMeters[0].Usage.Output.Value = &output
	b.InvocationMeters[0].Usage.Input.Inclusion = ""
	if _, _, err := tokenUsage(b); !errors.Is(err, budgetplan.ErrUnknown) {
		t.Fatal("missing inclusion semantics treated as exact usage", err)
	}
}
