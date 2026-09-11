package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func recoveryClaimFixture(t *testing.T, s *Store, c *LoopCommand, port *ReservationPort) *CallExecutionClaim {
	t.Helper()
	m, err := s.Manifest(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	original := originExecutionClaim(m.Admission.Origin.NodeRun)
	current := original
	c.Claim = &original
	port.CurrentOrigin = func(context.Context, NodeRunRequest) (CallBinding, error) {
		return CallBinding{Project: current.Project, RunID: current.RunID, Epoch: current.Epoch, ClaimToken: current.ClaimToken}, nil
	}
	port.Guard = func(_ context.Context, claim CallExecutionClaim, apply func() error) error {
		if claim != current {
			return ErrConflict
		}
		return apply()
	}
	return &current
}
func nextRecoveryClaim(c *LoopCommand, current *CallExecutionClaim) {
	next := *current
	next.Epoch++
	next.ClaimToken += "-replacement"
	*current = next
	c.Claim = &next
}
func TestRecoveryConsumesFinalAtStepCap(t *testing.T) {
	s, initial, port := configuredProductionRoute(t, false, func(c *AdmissionCommand, _ *admittedRoute) {
		c.Budget.MaxSteps = &BudgetLimit{Value: 1, Source: "bounded-probe", Principal: "fixture", Reason: "last permitted invocation"}
	})
	c := LoopCommand{Lane: initial.Lane, Run: initial.Run, Progress: ProgressPolicy{Revision: "step-cap-recovery", WindowSteps: 10}}
	current := recoveryClaimFixture(t, s, &c, &port)
	available := false
	port.Availability = func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		return SelectionCapacity{available, 0, 2}, nil
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); fmt.Fprint(w, nativeFinalStream()) }))
	defer server.Close()
	broken := true
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error {
		if broken {
			return errors.New("crash before result consumption")
		}
		return nil
	}})
	executor.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, port)
	if _, err := agent.ExecuteCodex(context.Background(), c, executor); !errors.Is(err, ErrRunWaiting) {
		t.Fatal(err)
	}
	available = true
	if _, err := agent.ExecuteCodex(context.Background(), c, executor); err == nil {
		t.Fatal("missing interruption")
	}
	broken = false
	nextRecoveryClaim(&c, current)
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	executor.store = reopened
	result, err := NewAgentExecutor(reopened, port).ExecuteCodex(context.Background(), c, executor)
	if err != nil || result.Outcome != "completed" || result.Output == nil || result.Budget.Steps != 1 || calls.Load() != 1 {
		t.Fatal("charged final discarded", result.Outcome, err)
	}
	nextCall := result
	capCommand := c
	capCommand.CodexComposition = true
	stopped, stopErr := reopened.nativeTurnAdmission(context.Background(), capCommand, &nextCall)
	if stopErr != nil || !stopped || nextCall.Budget.Reason != "step_limit" {
		t.Fatal("new invocation bypassed cap", stopErr)
	}
	replay, err := NewAgentExecutor(reopened, port).ExecuteCodex(context.Background(), c, executor)
	if err != nil || !reflect.DeepEqual(result, replay) || calls.Load() != 1 {
		t.Fatal("terminal replay changed", err)
	}
}
func TestRecoverySkipsSettledDispatchedQuotaFailure(t *testing.T) {
	s, c, port := automaticRuntime(t, RotationContinuity)
	current := recoveryClaimFixture(t, s, &c, &port)
	available := true
	authorize := func(_ context.Context, a FailureAdmission) error {
		if !a.UsageSettled || !a.QuotaAvailable {
			return ErrConflict
		}
		return nil
	}
	port.AuthorizeFailure = authorize
	port.Availability = func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		return SelectionCapacity{available, 0, 2}, nil
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			fmt.Fprint(w, codecStream())
		case 2:
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":{"code":"insufficient_quota"}}`)
		default:
			fmt.Fprint(w, nativeFinalStream())
		}
	}))
	defer server.Close()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{AuthorizeFailure: authorize, Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error {
		if calls.Load() == 1 {
			available = false
		}
		return nil
	}})
	executor.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, port)
	if _, err := agent.ExecuteCodex(context.Background(), c, executor); !errors.Is(err, ErrRunWaiting) {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER crash_wait_refresh BEFORE UPDATE OF state ON studio_loops WHEN NEW.state='waiting' BEGIN SELECT RAISE(ABORT,'crash before wait refresh'); END`); err != nil {
		t.Fatal(err)
	}
	available = true
	if _, err := agent.ExecuteCodex(context.Background(), c, executor); err == nil {
		t.Fatal("missing crash")
	}
	if _, err := s.db.Exec(`DROP TRIGGER crash_wait_refresh`); err != nil {
		t.Fatal(err)
	}
	original := settleReplayQuota(t, s, c, executor)
	observedAccount(t, s, "recovery-spare", "independent-workspace")
	nextRecoveryClaim(&c, current)
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	executor.store = reopened
	result, err := NewAgentExecutor(reopened, port).ExecuteCodex(context.Background(), c, executor)
	if err != nil || result.Outcome != "completed" || calls.Load() != 3 || len(result.Calls) != 1 || result.Budget.Steps != 3 {
		t.Fatal("settled failure treated as success", result.Outcome, calls.Load(), err)
	}
	var after []byte
	if err := s.db.QueryRow(`SELECT evidence FROM studio_http_responses WHERE json_extract(evidence,'$.Status')=429`).Scan(&after); err != nil || string(original) != string(after) {
		t.Fatal("original failure changed", err)
	}
}
func settleReplayQuota(t *testing.T, s *Store, c LoopCommand, e *CodexExecutor) []byte {
	t.Helper()
	var raw []byte
	if err := s.db.QueryRow(`SELECT evidence FROM studio_http_responses WHERE json_extract(evidence,'$.Status')=429`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var out DispatchEvidence
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	zero := uint64(0)
	measure := InvocationMeasure{Value: &zero, Unit: "tokens", Inclusion: "total", Source: "provider-receipt"}
	observation := CallConfirmation{RecordID: "verified", Lane: c.Lane, Run: c.Run, Dispatch: out.Dispatch, RequestDigest: out.RequestDigest, EvidenceReference: "verified-recovery-receipt", Source: "provider_receipt", ObservedAt: time.Now(), ReceiptDigest: sha256.Sum256([]byte("verified receipt fixture")), Effect: "ended", Usage: InvocationUsage{Input: measure, Output: measure}}
	if err := e.ConfirmCall(context.Background(), observation); err != nil {
		t.Fatal(err)
	}
	return raw
}
