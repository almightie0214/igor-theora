package studio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAutomaticPoliciesAcrossHealthyCalls(t *testing.T) {
	for _, mode := range []RotationMode{RotationContinuity, RotationSequential, RotationHeadroom} {
		t.Run(string(mode), func(t *testing.T) { verifyAutomaticPolicyCalls(t, mode) })
	}
}
func verifyAutomaticPolicyCalls(t *testing.T, mode RotationMode) {
	t.Helper()
	s, c, port := automaticRuntime(t, mode)
	var accounts []string
	port.Availability = func(_ context.Context, r SelectionRoute) (SelectionCapacity, error) {
		used := uint64(0)
		if mode == RotationHeadroom && len(accounts) > 0 && r.Account == accounts[0] {
			used = 1
		}
		return SelectionCapacity{Available: true, Used: used, Capacity: 2}, nil
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			fmt.Fprint(w, codecStream())
		} else {
			fmt.Fprint(w, nativeFinalStream())
		}
	}))
	defer server.Close()
	http := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(_ context.Context, r ReservationResult, _ DispatchEvidence) error {
		accounts = append(accounts, r.Binding.Route.Account)
		return nil
	}})
	http.transport.endpoint = server.URL
	result, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), c, http)
	if err != nil || result.Outcome != "completed" || len(accounts) != 2 {
		t.Fatal(result.Outcome, accounts, err)
	}
	changed := accounts[0] != accounts[1]
	if changed != (mode != RotationContinuity) {
		t.Fatal("policy replaced by implicit first-account pin", mode, accounts)
	}
}
