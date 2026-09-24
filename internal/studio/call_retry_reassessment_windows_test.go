package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckpointRecoveryCapabilityChangeResumesHTTP(t *testing.T) {
	ctx := t.Context()
	s, c, port := automaticRuntime(t, RotationContinuity)
	current := recoveryClaimFixture(t, s, &c, &port)
	port.AuthorizeFailure = func(context.Context, FailureAdmission) error { return nil }
	executor := NewCodexExecutor(s, DispatchPort{
		Validate:         func(context.Context, ReservationResult, CallExecutionClaim) error { return nil },
		AuthorizeFailure: port.AuthorizeFailure,
		ApplyAction: func(_ context.Context, a SettlementAction) (SettlementAck, error) {
			return SettlementAck{a.Reservation.ReservationID, a.Outcome, a.EvidenceRef, a.Reconcile}, nil
		},
	})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			t.Error(err)
		}
		if calls.Add(1) == 1 {
			fmt.Fprint(w, codecStream())
			return
		}
		fmt.Fprint(w, nativeFinalStream())
	}))
	t.Cleanup(server.Close)
	executor.transport.endpoint = server.URL
	if _, err := s.db.Exec(`CREATE TRIGGER interrupt_response BEFORE INSERT ON studio_http_responses
 WHEN NEW.kind='response' AND json_extract(NEW.evidence,'$.OAuth.Request.id') LIKE '%-inv-2'
 BEGIN SELECT RAISE(ABORT,'crash before response persistence'); END`); err != nil {
		t.Fatal(err)
	}
	if r, err := NewAgentExecutor(s, port).ExecuteCodex(ctx, c, executor); !errors.Is(err, ErrRunWaiting) || calls.Load() != 2 {
		t.Fatal("missing original interrupted invocation", r.Outcome, calls.Load(), err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER interrupt_response`); err != nil {
		t.Fatal(err)
	}
	executor.recovery.LocalAbandon = false
	if err := executor.retryCheckpointModelCalls(ctx, c.Lane, c.Run); err != nil || calls.Load() != 2 {
		t.Fatal("unsupported recovery did not wait", calls.Load(), err)
	}
	dispatch := string(c.Run) + "-inv-2-http"
	before, err := s.QueryRunLog(ctx, c.Lane, c.Run, dispatch)
	if err != nil || len(before.Records) != 1 || before.Records[0].Kind != "recovery_decision" {
		t.Fatal("missing wait", before.Records, err)
	}
	executor.recovery = CodexRecoveryCapabilities()
	nextRecoveryClaim(&c, current)
	s, err = OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	executor.store = s
	r, err := NewAgentExecutor(s, port).ExecuteCodex(ctx, c, executor)
	if err != nil || r.Outcome != "completed" || calls.Load() != 3 || len(r.Calls) != 1 {
		t.Fatal("changed capability did not start replacement", r.Outcome, calls.Load(), len(r.Calls), err)
	}
	assertRecoveryReplacement(t, s, c, executor, r, dispatch, before.Records[0].Digest)
}

func assertRecoveryReplacement(t *testing.T, s *Store, c LoopCommand, executor *CodexExecutor, r LoopResult, dispatch string, prior []byte) {
	t.Helper()
	ctx := t.Context()
	assertIntentOnlyCheckpointRetry(t, s, c, r)
	if len(r.Budget.ModelRetryCharges) != 1 || r.Budget.ModelRetryCharges[0].Invocation != string(c.Run)+"-inv-2" {
		t.Fatal("retry charge", r.Budget.ModelRetryCharges)
	}
	original, err := s.DispatchEvidence(ctx, c.Lane, c.Run, dispatch)
	if err != nil {
		t.Fatal(err)
	}
	wantCharge := uint64(original.Context.EstimatedInputTokens + original.Context.ReserveTokens)
	if r.Budget.ModelRetryCharges[0].Tokens != wantCharge {
		t.Fatal("wrong conservative charge", r.Budget.ModelRetryCharges, wantCharge)
	}
	after, err := s.QueryRunLog(ctx, c.Lane, c.Run, dispatch)
	if err != nil || len(after.Records) != 2 || !bytes.Equal(prior, after.Records[0].Digest) {
		t.Fatal("original decision changed", after.Records, err)
	}
	if reason, err := s.tokenUsageWaitReason(ctx, c.Run); err != nil || reason != tokenUsageReconciliationWait {
		t.Fatal("historical retry wait", reason, err)
	}
	setRecoveryTestLimit(t, s, c.Run, 1)
	if retried, err := executor.retryCheckpointModelCall(ctx, c.Lane, c.Run, dispatch); err != nil || !retried {
		t.Fatal("settled retry was reconsidered", retried, err)
	}
}

func TestCheckpointRecoveryReassessmentPreservesDecisions(t *testing.T) {
	ctx := t.Context()
	_, s, c := oauthDispatchFixture(t)
	wire, err := EncodeCodexInvocation(c.Request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, out, err := s.beginOAuthDispatch(ctx, c, wire)
	if err != nil {
		t.Fatal(err)
	}
	executor := NewCodexExecutor(s, DispatchPort{})
	executor.recovery.LocalAbandon = false
	var previous []CallRecordDetail
	for step := range 4 {
		switch step {
		case 1:
			executor.recovery = CodexRecoveryCapabilities()
			setRecoveryTestLimit(t, s, c.Run, 10)
		case 2:
			setRecoveryTestLimit(t, s, c.Run, 20)
		case 3:
			out.Status = 200
			if err := s.saveDispatch(ctx, out); err != nil {
				t.Fatal(err)
			}
		}
		for range 2 {
			if err := executor.retryCheckpointModelCalls(ctx, c.Lane, c.Run); err != nil {
				t.Fatal("reassessment", step, err)
			}
		}
		previous = assertRecoveryDecisions(t, s, c.Lane, c.Run, out.Dispatch, previous)
	}
	if retried, err := s.retriedModelCall(ctx, c.Run, out.Dispatch); err != nil || retried {
		t.Fatal("strict unknown usage admitted retry", retried, err)
	}
}

func assertRecoveryDecisions(t *testing.T, s *Store, lane LaneRef, run AgentRunID, dispatch string, previous []CallRecordDetail) []CallRecordDetail {
	t.Helper()
	log, err := s.QueryRunLog(t.Context(), lane, run, dispatch)
	if err != nil {
		t.Fatal(err)
	}
	var decisions []CallRecordDetail
	for _, record := range log.Records {
		if record.Kind == "recovery_decision" {
			decisions = append(decisions, record)
		}
	}
	if len(decisions) != len(previous)+1 {
		t.Fatalf("changed assessment needs one new decision: %d -> %d", len(previous), len(decisions))
	}
	for i := range previous {
		if previous[i].ID != decisions[i].ID || !bytes.Equal(previous[i].Digest, decisions[i].Digest) {
			t.Fatal("decision overwritten", i)
		}
	}
	return decisions
}

func setRecoveryTestLimit(t *testing.T, s *Store, run AgentRunID, value uint64) {
	t.Helper()
	if err := s.transaction(t.Context(), func(tx *sql.Tx) error {
		head, b, err := loadCallBudget(t.Context(), tx, run)
		if err != nil {
			return err
		}
		b.Limits.InputTokens = &BudgetLimit{Value: value, Source: "operator", Principal: "owner", Reason: "strict recovery cap"}
		return saveBudget(t.Context(), tx, head, &b)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCheckpointRecoveryConfirmedWaitIsHistorical(t *testing.T) {
	for _, effect := range []string{"unknown", "ended", "not_dispatched"} {
		t.Run(effect, func(t *testing.T) {
			ctx := t.Context()
			_, s, c := oauthDispatchFixture(t)
			wire, err := EncodeCodexInvocation(c.Request, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			_, out, err := s.beginOAuthDispatch(ctx, c, wire)
			if err != nil {
				t.Fatal(err)
			}
			executor := NewCodexExecutor(s, DispatchPort{})
			executor.recovery.LocalAbandon = false
			if err := executor.retryCheckpointModelCalls(ctx, c.Lane, c.Run); err != nil {
				t.Fatal(err)
			}
			confirmation := CallConfirmation{Lane: c.Lane, Run: c.Run, Dispatch: out.Dispatch, RecordID: "provider-confirmation", RequestDigest: out.RequestDigest, Source: "provider_receipt", EvidenceReference: "provider/receipt", ObservedAt: time.Now(), ReceiptDigest: sha256.Sum256([]byte("receipt")), Effect: effect}
			if err := s.recordCallConfirmation(ctx, confirmation); err != nil {
				t.Fatal(err)
			}
			want := tokenUsageReconciliationWait
			if effect == "unknown" {
				want = tokenUsageOwnerDecisionWait
			}
			if got, err := s.tokenUsageWaitReason(ctx, c.Run); err != nil || got != want {
				t.Fatal("confirmation wait", got, want, err)
			}
			if err := executor.retryCheckpointModelCalls(ctx, c.Lane, c.Run); err != nil {
				t.Fatal(err)
			}
			log, err := s.QueryRunLog(ctx, c.Lane, c.Run, out.Dispatch)
			if err != nil || len(log.Records) != 2 {
				t.Fatal("confirmation was reconsidered", log.Records, err)
			}
			var raw []byte
			if err := s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
				t.Fatal(err)
			}
			var b BudgetSummary
			if err := json.Unmarshal(raw, &b); err != nil || len(b.ModelRetryCharges) != 0 {
				t.Fatal("confirmation acquired retry charge", b.ModelRetryCharges, err)
			}
		})
	}
}
