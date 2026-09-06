package studio

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func oauthDispatchFixture(t *testing.T) (string, *Store, CodexDispatchCommand) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "oauth.sqlite")
	_, s := openJournal(t, path)
	c, reserve := selectionFixture(t, s, true)
	a, err := s.Account(context.Background(), "account-a")
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.activateVerifiedGrant(context.Background(), activationFor(a, "activate"), fixtureGrant("subject"))
	if err != nil {
		t.Fatal(err)
	}
	selected, _, err := s.SelectCall(context.Background(), c, reserve)
	if err != nil {
		t.Fatal(err)
	}
	r := codecRequest()
	r.ID, r.Scope.Model, r.Scope.Principal = c.Invocation, selected.Binding.Route.Model, a.PrincipalRef
	r.RouteRevision, r.CapabilityRevision = "catalog-fixture", CodexProfileRevision
	o := CatalogObservation{Revision: r.RouteRevision, Profile: CodexProfileRevision, Scope: ObservationScope{"openai", "oauth", CodexProfile().Endpoint, a.PrincipalRef}, Source: codexModelsSource, ObservedAt: time.Now().UTC(), Models: []CatalogModel{{ID: r.Scope.Model, Efforts: []string{"medium"}, Tiers: []string{""}}}}
	if err = s.recordCatalog(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	return path, s, CodexDispatchCommand{Lane: c.Lane, Run: c.Run, Selection: selected.ID, Prepared: a, Request: r}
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
			port := DispatchPort{Validate: func(context.Context, ReservationResult) error {
				if tc.noDispatch {
					return ErrConflict
				}
				return nil
			}, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { settlements++; return crash }}
			e := NewCodexExecutor(s, port)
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
			before := calls
			if _, err = e.Dispatch(ctx, c); err == nil || calls != before {
				t.Fatal("duplicate HTTP", err)
			}
			e.port.Settle = func(context.Context, ReservationResult, DispatchEvidence) error { return nil }
			if err = e.SettleDispatch(ctx, c.Lane, c.Run, out.Dispatch); err != nil || calls != before {
				t.Fatal("settlement replay", err)
			}
			assertOAuthBudgetReceipt(t, s, c, !tc.noDispatch, false)
		})
	}
}
