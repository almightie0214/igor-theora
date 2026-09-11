package studio

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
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
	if (len(b.InvocationMeters) == 1) != meter || (len(b.SettlementUnsettled) == 1) != pending {
		t.Fatalf("meter/settlement persistence: %+v", b)
	}
}

func TestOAuthDispatchDurability(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		noDispatch bool
	}{
		{"terminal", codecStream(), 200, false},
		{"unknown", "data: [DONE]\n\n", 200, false},
		{"unauthorized", "", 401, false},
		{"abort", "", 200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, s, c := oauthDispatchFixture(t)
			ctx := context.Background()
			calls, settlements := 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Header.Get("Authorization") != "Bearer fixture-access" {
					t.Error("credential mismatch")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			crash := errors.New("settlement interrupted")
			port := fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error {
				if tc.noDispatch {
					return ErrConflict
				}
				return nil
			}, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { settlements++; return crash }}
			e := newTestCodexExecutor(s, port)
			e.transport.endpoint = server.URL
			out, err := e.Dispatch(ctx, c)
			if !errors.Is(err, crash) {
				t.Fatalf("dispatch: %v", err)
			}
			if (calls == 0) != tc.noDispatch || settlements != 1 || out.OAuth.NoDispatch != tc.noDispatch {
				t.Fatalf("calls=%d settlements=%d", calls, settlements)
			}
			s.Shutdown()
			if err = s.db.Close(); err != nil {
				t.Fatal(err)
			}
			_, s = openJournal(t, path)
			e.store = s
			saved, err := s.DispatchEvidence(ctx, c.Lane, c.Run, out.Dispatch)
			if err != nil || !reflect.DeepEqual(out, saved) {
				t.Fatalf("reopen: %v", err)
			}
			assertOAuthBudgetReceipt(t, s, c, !tc.noDispatch, true)
			assertOAuthProjectionPhases(t, s, c, tc.noDispatch)
			before := calls
			if _, err = e.Dispatch(ctx, c); err == nil || calls != before {
				t.Fatal("duplicate HTTP", err)
			}
			setTestSettlement(e, func(context.Context, ReservationResult, DispatchEvidence) error { return nil })
			if err = e.SettleDispatch(ctx, c.Lane, c.Run, out.Dispatch); err != nil || calls != before {
				t.Fatal("settlement replay", err)
			}
			assertOAuthBudgetReceipt(t, s, c, !tc.noDispatch, false)
		})
	}
}
