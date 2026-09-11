package studio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSameRunQuotaObservationRotatesContinuity(t *testing.T) {
	s, c, port := automaticRuntime(t, RotationContinuity)
	observedAccount(t, s, "independent", "independent-workspace")
	calls := 0
	var accounts []AccountID
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			fmt.Fprint(w, codecStream())
		} else {
			fmt.Fprint(w, nativeFinalStream())
		}
	}))
	defer server.Close()
	executor := quotaRotationExecutor(t, s, server.URL, &accounts)
	result, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), c, executor)
	if err != nil || result.Outcome != "completed" || len(accounts) != 2 || accounts[0] == accounts[1] || result.Run != c.Run || len(result.Calls) != 1 || result.Budget.Steps != 2 {
		t.Fatal("quota continuation", result.Outcome, accounts, err)
	}
	first, err := s.Account(context.Background(), accounts[0])
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Account(context.Background(), accounts[1])
	if err != nil {
		t.Fatal(err)
	}
	if first.Spec.QuotaGroup == second.Spec.QuotaGroup {
		t.Fatal("shared quota alias was treated as new capacity")
	}

}
func TestFixedQuotaWaitDoesNotExpandGlobalCandidates(t *testing.T) {
	s, initial, port := productionRouteSetup(t, false)
	observedAccount(t, s, "spare", "independent-workspace")
	c := LoopCommand{Lane: initial.Lane, Run: initial.Run, Progress: ProgressPolicy{Revision: "fixed-quota", WindowSteps: 10}}
	var accounts []AccountID
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, codecStream()) }))
	defer server.Close()
	executor := quotaRotationExecutor(t, s, server.URL, &accounts)
	result, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), c, executor)
	if !errors.Is(err, ErrRunWaiting) || len(accounts) != 1 || result.Outcome != "waiting" || result.Budget.Steps != 1 {
		t.Fatal("fixed scope expanded", result.Outcome, accounts, err)
	}
}
func quotaRotationExecutor(t *testing.T, s *Store, url string, accounts *[]AccountID) *CodexExecutor {
	t.Helper()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(ctx context.Context, _ ReservationResult, e DispatchEvidence) error {
		*accounts = append(*accounts, e.OAuth.Grant.Account)
		if len(*accounts) != 1 {
			return nil
		}
		a, err := s.Account(ctx, e.OAuth.Grant.Account)
		if err != nil {
			return err
		}
		q, err := decodeCodexQuota([]byte(`{"rate_limit":{"primary_window":{"used_percent":100,"limit_window_seconds":18000}}}`), "quota-exhausted", ObservationScope{"openai", "oauth", CodexProfile().Endpoint, a.PrincipalRef}, time.Now().UTC())
		if err != nil {
			return err
		}
		q.Binding = &ObservationBinding{e.OAuth.Grant, a.ConfigurationRevision}
		return s.recordQuota(ctx, q)
	}})
	executor.transport.endpoint = url
	return executor
}
