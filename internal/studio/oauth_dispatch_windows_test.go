package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func oauthDispatchFixture(t *testing.T) (string, *Store, CodexDispatchCommand) {
	t.Helper()
	s, c, _ := productionRouteFixture(t)
	var sequence int
	var name, path string
	if err := s.db.QueryRow("PRAGMA database_list").Scan(&sequence, &name, &path); err != nil {
		t.Fatal(err)
	}
	return path, s, c
}

func assertOAuthBudgetReceipt(t *testing.T, s *Store, c CodexDispatchCommand, meter, pending bool) {
	t.Helper()
	var raw []byte
	if err := s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var b BudgetSummary
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	if (len(b.InvocationMeters) == 1) != meter || (len(b.UnsettledEffects) == 1) != pending {
		t.Fatalf("meter/settlement persistence: %+v", b)
	}
}

func TestOAuthDispatchDurability(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		outcome    string
		wantErr    error
	}{
		{"terminal", codecStream(), 200, "terminated", nil},
		{"unknown", "data: [DONE]\n\n", 200, "effect_unknown", errRecoveredSettledFailure},
		{"unauthorized", "", 401, "effect_unknown", errRecoveredSettledFailure},
		{"abort", "", 200, "not_dispatched", context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, s, c := oauthDispatchFixture(t)
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Header.Get("Authorization") != "Bearer fixture-access" {
					t.Error("credential mismatch")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(server.Close)
			executor := NewCodexExecutor(s)
			executor.transport.endpoint = server.URL
			noSend := tc.outcome == "not_dispatched"
			out, err := dispatchDurabilityCase(t, executor, c, noSend)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("dispatch: got %v, want %v", err, tc.wantErr)
			}
			if (calls == 0) != noSend || out.Invocation.NoDispatch != noSend {
				t.Fatalf("calls=%d no-dispatch=%t", calls, out.Invocation.NoDispatch)
			}
			s.Shutdown()
			if err = s.db.Close(); err != nil {
				t.Fatal(err)
			}
			_, reopened := openJournal(t, path)
			executor.store = reopened
			assertDurableDispatch(t, reopened, c, out, tc.outcome)
			before := calls
			if _, err = executor.Dispatch(t.Context(), c); err == nil || calls != before {
				t.Fatal("stored response authorized duplicate HTTP", err)
			}
			assertReadOnlyDispatchSettlement(t, executor, c, out, tc.outcome)
			if calls != before {
				t.Fatal("settlement replay sent HTTP")
			}
		})
	}
}

// Cancellation after intent creation proves no-send through the actual transport
// owner; the test does not inject a removed cross-owner settlement callback.
func dispatchDurabilityCase(t *testing.T, e *CodexExecutor, c CodexDispatchCommand, noSend bool) (DispatchEvidence, error) {
	t.Helper()
	if !noSend {
		return e.Dispatch(t.Context(), c)
	}
	wire, err := EncodeCodexInvocation(c.Request, c.Mappings, c.Private)
	if err != nil {
		t.Fatal(err)
	}
	selected, intent, err := e.store.beginOAuthDispatch(t.Context(), c, wire)
	if err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	return e.dispatchIntent(cancelled, c, wire, selected, intent, time.Now())
}

func assertDurableDispatch(t *testing.T, s *Store, c CodexDispatchCommand, out DispatchEvidence, outcome string) {
	t.Helper()
	saved, err := s.DispatchEvidence(t.Context(), c.Lane, c.Run, out.Dispatch)
	if err != nil || !reflect.DeepEqual(out, saved) {
		t.Fatalf("reopened response changed: %v", err)
	}
	operation := requireCallOperationEvidence(t, s, c.Lane, c.Run, out.Dispatch)
	if operation.Outcome != outcome || !operation.Intent || !operation.Response {
		t.Fatalf("operation: %+v", operation)
	}
	if outcome == "effect_unknown" {
		if len(operation.Records) != 2 || operation.Records[0].Kind != "response" || operation.Records[1].Kind != "retry_disposition" || operation.Records[1].Recovery == nil {
			t.Fatal("response/retry evidence lost", operation.Records)
		}
		if operation.Usage == nil || operation.Usage.Input.Value != nil || operation.Usage.Output.Value != nil {
			t.Fatal("unknown usage fabricated a known amount", operation.Usage)
		}
	}
	noSend := outcome == "not_dispatched"
	assertOAuthBudgetReceipt(t, s, c, !noSend, false)
	assertOAuthProjectionPhases(t, s, c, noSend)
}

func assertReadOnlyDispatchSettlement(t *testing.T, e *CodexExecutor, c CodexDispatchCommand, out DispatchEvidence, outcome string) {
	t.Helper()
	// Reading/replaying a persisted response never invokes Flow or updates a meter.
	var before []byte
	if err := e.store.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&before); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := e.SettleDispatch(t.Context(), c.Lane, c.Run, out.Dispatch); err != nil {
			t.Fatal("settlement replay", err)
		}
	}
	var after []byte
	if err := e.store.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("settlement replay changed accounting")
	}
	assertDurableDispatch(t, e.store, c, out, outcome)
}
