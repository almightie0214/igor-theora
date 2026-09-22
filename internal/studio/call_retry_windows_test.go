package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type interruptedModelBody struct{}

func (interruptedModelBody) Read([]byte) (int, error) { return 0, context.Canceled }
func (interruptedModelBody) Close() error             { return nil }

func TestCheckpointModelRetryPreservesHistory(t *testing.T) {
	for _, phase := range []string{"response_headers", "transport_read"} {
		for _, restart := range []bool{false, true} {
			name := phase + "/live"
			if restart {
				name = phase + "/restart"
			}
			t.Run(name, func(t *testing.T) { testCheckpointModelRetry(t, restart, phase) })
		}
	}
}

func TestCodexRecoveryCapabilitiesAreExplicit(t *testing.T) {
	caps := CodexRecoveryCapabilities()
	if !caps.supports(InvocationScope{Provider: "openai", Protocol: CodexProtocol}) {
		t.Fatal("missing Codex recovery capability")
	}
	if caps.ResponseLookup || caps.Cancellation || caps.TerminationCheck || caps.ProviderManagedEffects {
		t.Fatal("unsupported remote recovery advertised", caps)
	}
	if !caps.LateResponse || !caps.LateUsage || !caps.LocalAbandon {
		t.Fatal("implemented local recovery omitted", caps)
	}
	if caps.supports(InvocationScope{Provider: "other", Protocol: "unknown"}) {
		t.Fatal("unknown provider received recovery authority")
	}
	ended := DispatchEvidence{OAuth: &OAuthDispatchEvidence{Request: InvocationRequest{Scope: InvocationScope{Provider: "openai", Protocol: CodexProtocol}}, Result: InvocationResult{Terminal: InvocationTerminal{Effect: "ended"}}}}
	if decision := decideCheckpointRecovery(BudgetSummary{}, ended, caps); decision.Action != "consume_original" {
		t.Fatal("ended response became a retry", decision)
	}
}

func TestCheckpointRetryUsesSupervisorCompletion(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	ctx := context.Background()
	invocation, event := "supervisor-finished", "assessment-finished"
	if _, err := s.db.Exec(`INSERT INTO studio_token_assessments VALUES(?,?,?,?,?,?)`, event, "budget-account", c.Run, invocation, []byte(`{}`), []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO studio_token_results VALUES(?,?)`, event, []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	out := DispatchEvidence{OAuth: &OAuthDispatchEvidence{Request: InvocationRequest{ID: invocation, OutputContract: "token_assessment"}}}
	var complete bool
	if err := s.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		complete, err = checkpointAttemptComplete(ctx, tx, c.Run, out)
		return err
	}); err != nil || !complete {
		t.Fatal("accepted supervisor assessment was not complete", complete, err)
	}
}

func TestCheckpointRetryRecordsStrictBudgetWait(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	ctx := context.Background()
	wire, err := EncodeCodexInvocation(c.Request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, out, err := s.beginOAuthDispatch(ctx, c, wire)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.transaction(ctx, func(tx *sql.Tx) error {
		head, budget, err := loadCallBudget(ctx, tx, c.Run)
		if err != nil {
			return err
		}
		budget.Limits.InputTokens = &BudgetLimit{Value: 1, Source: "operator", Principal: "owner", Reason: "strict test cap"}
		return saveBudget(ctx, tx, head, &budget)
	}); err != nil {
		t.Fatal(err)
	}
	executor := NewCodexExecutor(s, DispatchPort{ApplyAction: func(context.Context, SettlementAction) (SettlementAck, error) {
		t.Fatal("strict cap released reservation")
		return SettlementAck{}, nil
	}})
	if retried, err := executor.retryCheckpointModelCall(ctx, c.Lane, c.Run, out.Dispatch); err != nil || retried {
		t.Fatal("strict cap admitted retry", retried, err)
	}
	if retried, err := executor.retryCheckpointModelCall(ctx, c.Lane, c.Run, out.Dispatch); err != nil || retried {
		t.Fatal("strict-cap decision replay changed", retried, err)
	}
	log, err := s.QueryRunLog(ctx, c.Lane, c.Run, out.Dispatch)
	if err != nil {
		t.Fatal(err)
	}
	if len(log.Records) != 1 || log.Records[0].Recovery == nil {
		t.Fatal("missing durable recovery decision", log.Records)
	}
	recovery := log.Records[0].Recovery
	if recovery.Action != "wait_for_policy" || recovery.Reason != "budget_uncertainty" || recovery.NextAction != "approve_uncertainty_or_confirm_usage" {
		t.Fatal("wrong strict-cap recovery", recovery)
	}
}

func TestCheckpointRetryRecordsCapabilityWaits(t *testing.T) {
	base := CodexRecoveryCapabilities()
	for _, tc := range []struct {
		name, action, reason string
		caps                 InvocationRecoveryCapabilities
	}{
		{"scope_mismatch", "wait_for_evidence", "recovery_capability_unavailable", InvocationRecoveryCapabilities{Provider: "other", Protocol: "other"}},
		{"provider_effect", "wait_for_evidence", "provider_effect_uncertain", func() InvocationRecoveryCapabilities { c := base; c.ProviderManagedEffects = true; return c }()},
		{"response_lookup", "confirm_original", "provider_recovery_available", func() InvocationRecoveryCapabilities { c := base; c.ResponseLookup = true; return c }()},
		{"cancellation", "confirm_original", "provider_recovery_available", func() InvocationRecoveryCapabilities { c := base; c.Cancellation = true; return c }()},
		{"termination_check", "confirm_original", "provider_recovery_available", func() InvocationRecoveryCapabilities { c := base; c.TerminationCheck = true; return c }()},
		{"no_local_abandon", "wait_for_evidence", "recovery_capability_unavailable", func() InvocationRecoveryCapabilities { c := base; c.LocalAbandon = false; return c }()},
	} {
		t.Run(tc.name, func(t *testing.T) { testCheckpointRecoveryWait(t, tc.caps, tc.action, tc.reason) })
	}
}

func testCheckpointRecoveryWait(t *testing.T, caps InvocationRecoveryCapabilities, action, reason string) {
	t.Helper()
	_, s, c := oauthDispatchFixture(t)
	ctx := context.Background()
	wire, err := EncodeCodexInvocation(c.Request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, out, err := s.beginOAuthDispatch(ctx, c, wire)
	if err != nil {
		t.Fatal(err)
	}
	settlements := 0
	executor := NewCodexExecutor(s, DispatchPort{ApplyAction: func(context.Context, SettlementAction) (SettlementAck, error) {
		settlements++
		return SettlementAck{}, nil
	}})
	executor.recovery = caps
	if retried, err := executor.retryCheckpointModelCall(ctx, c.Lane, c.Run, out.Dispatch); err != nil || retried {
		t.Fatal("capability wait admitted retry", retried, err)
	}
	log, err := s.QueryRunLog(ctx, c.Lane, c.Run, out.Dispatch)
	if err != nil {
		t.Fatal(err)
	}
	if settlements != 0 || len(log.Records) != 1 || log.Records[0].Kind != "recovery_decision" || log.Records[0].Recovery == nil {
		t.Fatal("recovery wait released or disappeared", settlements, log.Records)
	}
	if got := log.Records[0].Recovery; got.Action != action || got.Reason != reason || got.EstimatedTokens != 0 {
		t.Fatal("wrong capability recovery", got)
	}
	if wait, err := s.tokenUsageWaitReason(ctx, c.Run); err != nil || wait != tokenUsageOwnerDecisionWait {
		t.Fatal("recovery decision was replaced by a generic usage wait", wait, err)
	}
}

func testCheckpointModelRetry(t *testing.T, restart bool, phase string) {
	s, c, port := automaticRuntime(t, RotationContinuity)
	current := recoveryClaimFixture(t, s, &c, &port)
	port.AuthorizeFailure = func(_ context.Context, a FailureAdmission) error {
		if !a.UsageSettled || !a.QuotaAvailable {
			return ErrConflict
		}
		return nil
	}
	calls := 0
	executor := NewCodexExecutor(s, DispatchPort{
		Validate:         func(context.Context, ReservationResult, CallExecutionClaim) error { return nil },
		AuthorizeFailure: port.AuthorizeFailure,
		ApplyAction: func(_ context.Context, a SettlementAction) (SettlementAck, error) {
			return SettlementAck{a.Reservation.ReservationID, a.Outcome, a.EvidenceRef, a.Reconcile}, nil
		},
	})
	executor.transport.client = &http.Client{Transport: codexKeysRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		var body io.ReadCloser = io.NopCloser(strings.NewReader(nativeFinalStream()))
		if calls == 1 {
			body = io.NopCloser(strings.NewReader(codecStream()))
		}
		if calls == 2 {
			if phase == "response_headers" {
				return nil, context.Canceled
			}
			body = interruptedModelBody{}
		}
		if calls > 3 {
			t.Fatal("unexpected HTTP replay")
		}
		return &http.Response{StatusCode: 200, Body: body, Header: make(http.Header)}, nil
	})}
	if restart {
		installDeferredCommitFailure(t, s, `CREATE TRIGGER interrupt_retry AFTER INSERT ON studio_http_responses WHEN NEW.kind='retry_disposition' BEGIN INSERT INTO deferred_failure VALUES(1,99); END`)
	}
	r, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), c, executor)
	if restart {
		r, s = resumeInterruptedModelRetry(t, s, &c, port, current, executor, r, err, calls)
		err = nil
	}
	if err != nil || r.Outcome != "completed" || calls != 3 || len(r.Calls) != 1 {
		t.Fatalf("%s calls=%d tools=%d err=%v", r.Outcome, calls, len(r.Calls), err)
	}
	assertModelRetryEvidence(t, s, c, executor, r)
}

func TestCheckpointRetryRecoversIntentWithoutResponse(t *testing.T) {
	s, c, port := automaticRuntime(t, RotationContinuity)
	current := recoveryClaimFixture(t, s, &c, &port)
	port.AuthorizeFailure = func(_ context.Context, a FailureAdmission) error {
		if !a.UsageSettled || !a.QuotaAvailable {
			return ErrConflict
		}
		return nil
	}
	executor := NewCodexExecutor(s, DispatchPort{
		Validate:         func(context.Context, ReservationResult, CallExecutionClaim) error { return nil },
		AuthorizeFailure: port.AuthorizeFailure,
		ApplyAction: func(_ context.Context, a SettlementAction) (SettlementAck, error) {
			return SettlementAck{a.Reservation.ReservationID, a.Outcome, a.EvidenceRef, a.Reconcile}, nil
		},
	})
	calls := 0
	executor.transport.client = &http.Client{Transport: codexKeysRoundTrip(func(*http.Request) (*http.Response, error) {
		calls++
		body := nativeFinalStream()
		if calls == 1 {
			body = codecStream()
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}
	if _, err := s.db.Exec(`CREATE TRIGGER interrupt_response BEFORE INSERT ON studio_http_responses
 WHEN NEW.kind='response' AND json_extract(NEW.evidence,'$.OAuth.Request.id') LIKE '%-inv-2'
 BEGIN SELECT RAISE(ABORT,'crash before response persistence'); END`); err != nil {
		t.Fatal(err)
	}
	r, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), c, executor)
	if !errors.Is(err, ErrRunWaiting) || calls != 2 {
		t.Fatal("missing intent-only interruption", calls, r.Outcome, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER interrupt_response`); err != nil {
		t.Fatal(err)
	}
	nextRecoveryClaim(&c, current)
	s, err = OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	executor.store = s
	r, err = NewAgentExecutor(s, port).ExecuteCodex(context.Background(), c, executor)
	if err != nil || r.Outcome != "completed" || calls != 3 || len(r.Calls) != 1 {
		t.Fatal("checkpoint recovery", calls, r.Outcome, err)
	}
	assertIntentOnlyCheckpointRetry(t, s, c, r)
}

func assertIntentOnlyCheckpointRetry(t *testing.T, s *Store, c LoopCommand, r LoopResult) {
	t.Helper()
	dispatch := string(c.Run) + "-inv-2-http"
	var responses, retries int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE dispatch=? AND kind='response'`, dispatch).Scan(&responses); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE dispatch=? AND kind='retry_disposition'`, dispatch).Scan(&retries); err != nil {
		t.Fatal(err)
	}
	if responses != 0 || retries != 1 {
		t.Fatal("intent evidence was replaced", responses, retries)
	}
	if total := r.Budget.InvocationMeterTotal("input"); total.Value != nil || len(total.Unknown) != 1 {
		t.Fatal("intent usage uncertainty lost", total)
	}
}

func resumeInterruptedModelRetry(t *testing.T, s *Store, c *LoopCommand, port ReservationPort, current *CallExecutionClaim, executor *CodexExecutor, r LoopResult, err error, calls int) (LoopResult, *Store) {
	t.Helper()
	if !errors.Is(err, ErrRunWaiting) || calls != 2 {
		t.Fatal("missing interrupted retry", calls, err)
	}
	// An unrelated failed HTTP must not prevent replay of the completed Tool.
	if _, err := s.ConsumeInvocationTurn(context.Background(), c.Lane, c.Run, r.Dispatches[0]); err != nil {
		t.Fatal("completed receipt replay blocked", err)
	}
	if _, err := s.consumeToolResult(context.Background(), c.Run, ToolCall{ID: "new-call", Lane: c.Lane, Run: c.Run, Tool: "workspace.read"}, nil); err == nil {
		t.Fatal("new tool escaped unresolved call fence")
	}
	if _, err := s.db.Exec(`DROP TRIGGER interrupt_retry`); err != nil {
		t.Fatal(err)
	}
	nextRecoveryClaim(c, current)
	s, err = OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	executor.store = s
	r, err = NewAgentExecutor(s, port).ExecuteCodex(context.Background(), *c, executor)
	if err != nil {
		t.Fatal(err)
	}
	return r, s
}

func assertModelRetryEvidence(t *testing.T, s *Store, c LoopCommand, executor *CodexExecutor, r LoopResult) {
	t.Helper()
	if total := r.Budget.InvocationMeterTotal("input"); total.Value != nil || len(total.Unknown) != 1 {
		t.Fatalf("unknown usage erased: %+v", total)
	}
	dispatch := r.Dispatches[1]
	var original []byte
	if err := s.db.QueryRow(`SELECT evidence FROM studio_http_responses WHERE dispatch=? AND kind='response'`, dispatch).Scan(&original); err != nil {
		t.Fatal(err)
	}
	if retried, err := s.retriedModelCall(context.Background(), c.Run, dispatch); !retried || err != nil {
		t.Fatal(retried, err)
	}
	assertProjectedModelRetry(t, s, c, dispatch)
	if retry, err := executor.retryCheckpointModelCall(context.Background(), c.Lane, c.Run, dispatch); !retry || err != nil {
		t.Fatal("retry receipt not idempotent", retry, err)
	}
	assertModelRetryAccounting(t, s, c, r, dispatch, original)
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	if retried, err := reopened.retriedModelCall(context.Background(), c.Run, dispatch); !retried || err != nil {
		t.Fatal(retried, err)
	}
	if _, err := reopened.confirmedCall(context.Background(), c.Run, dispatch); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("abandonment became provider confirmation", err)
	}
	assertLateModelRetryConfirmation(t, s, c, executor, dispatch, r)
}

func assertProjectedModelRetry(t *testing.T, s *Store, c LoopCommand, dispatch string) {
	t.Helper()
	log, err := s.QueryRunLog(context.Background(), c.Lane, c.Run, dispatch)
	if err != nil {
		t.Fatal(err)
	}
	var recovery *CallRecoveryDetail
	for _, record := range log.Records {
		if record.Kind == "retry_disposition" {
			recovery = record.Recovery
		}
	}
	if recovery == nil || recovery.Purpose != "worker" || recovery.Action != "abandon_and_retry" || recovery.Reason != "worker_checkpoint_incomplete" || recovery.EstimatedTokens == 0 {
		t.Fatal("worker recovery projection", recovery)
	}
}

func assertLateModelRetryConfirmation(t *testing.T, s *Store, c LoopCommand, e *CodexExecutor, dispatch string, r LoopResult) {
	t.Helper()
	out, err := s.DispatchEvidence(context.Background(), c.Lane, c.Run, dispatch)
	if err != nil {
		t.Fatal(err)
	}
	one := uint64(1)
	m := InvocationMeasure{Value: &one, Unit: "tokens", Inclusion: "total", Source: "provider_receipt"}
	confirmation := CallConfirmation{Lane: c.Lane, Run: c.Run, Dispatch: dispatch, RecordID: "late-actual", RequestDigest: out.RequestDigest, Source: "provider_receipt", EvidenceReference: "provider/late", ObservedAt: time.Now(), ReceiptDigest: sha256.Sum256([]byte("provider receipt")), Effect: "ended", Usage: InvocationUsage{Input: m, Output: m}}
	for i := 0; i < 2; i++ {
		if err := e.ConfirmCall(context.Background(), confirmation); err != nil {
			t.Fatal(err)
		}
	}
	var raw []byte
	if err := s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var b BudgetSummary
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	before, _, _ := tokenUsage(*r.Budget)
	after, _, err := tokenUsage(b)
	if err != nil || before == nil || after == nil || *after != *before || b.InvocationMeterTotal("input").Value == nil {
		t.Fatal("late usage refilled supervision or stayed unknown", before, after, err)
	}
}

func assertModelRetryAccounting(t *testing.T, s *Store, c LoopCommand, r LoopResult, dispatch string, original []byte) {
	t.Helper()
	var after []byte
	if err := s.db.QueryRow(`SELECT evidence FROM studio_http_responses WHERE dispatch=? AND kind='response'`, dispatch).Scan(&after); err != nil || !bytes.Equal(original, after) {
		t.Fatal("original response changed", err)
	}
	used, samples, err := tokenUsage(*r.Budget)
	if err != nil || used == nil || len(samples) != 2 || *used < r.Budget.ModelRetryCharges[0].Tokens {
		t.Fatal("supervision lost retry debit", used, samples, err)
	}
	var raw []byte
	if err := s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var b BudgetSummary
	if err := json.Unmarshal(raw, &b); err != nil || len(b.ModelRetryCharges) != 1 {
		t.Fatal("duplicate retry charge", err)
	}
}
