package studio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRunningWaitRecoveryConsumesResponseWithoutResending(t *testing.T) {
	s, c, port := automaticRuntime(t)
	ctx := context.Background()
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	firstOwner := originExecutionClaim(m.Admission.Origin.NodeRun)
	current := firstOwner
	c.Claim = &firstOwner
	port.CurrentOrigin = func(context.Context, NodeRunRequest) (CallBinding, error) {
		return CallBinding{Project: current.Project, RunID: current.RunID, Epoch: current.Epoch, ClaimToken: current.ClaimToken}, nil
	}
	port.Guard = func(_ context.Context, claim CallExecutionClaim, apply func() error) error {
		if claim != current {
			return ErrConflict
		}
		return apply()
	}
	available := false
	port.Availability = func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		return SelectionCapacity{Available: available, Capacity: 2}, nil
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
	broken := true
	http := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error {
		if broken {
			return errors.New("interrupted settlement")
		}
		return nil
	}})
	http.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, port)
	if _, err := agent.ExecuteCodex(ctx, c, http); !errors.Is(err, ErrRunWaiting) {
		t.Fatal(err)
	}
	available = true
	if _, err := agent.ExecuteCodex(ctx, c, http); err == nil {
		t.Fatal("interruption missing")
	}
	assertRecoveredWait(t, s, c, port, http, &current, firstOwner, &broken, &calls)
}
func assertRecoveredWait(t *testing.T, s *Store, c LoopCommand, port ReservationPort, http *CodexExecutor, current *CallExecutionClaim, old CallExecutionClaim, broken *bool, calls *int) {
	t.Helper()
	var state string
	if err := s.db.QueryRow(`SELECT state FROM studio_loops WHERE run_id=?`, c.Run).Scan(&state); err != nil || state != "waiting" {
		t.Fatal("missing crash fence", state, err)
	}
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	next := old
	next.Epoch++
	next.ClaimToken = "replacement-owner"
	*current = next
	c.Claim = &next
	*broken = false
	http.store = reopened
	result, err := NewAgentExecutor(reopened, port).ExecuteCodex(context.Background(), c, http)
	if err != nil || result.Outcome != "completed" || *calls != 2 || len(result.Calls) != 1 || result.Budget.Steps != 2 {
		t.Fatal("recovery failed", result.Outcome, *calls, len(result.Calls), err)
	}
	c.Claim = &old
	if _, err := NewAgentExecutor(reopened, port).ExecuteCodex(context.Background(), c, http); !errors.Is(err, ErrConflict) {
		t.Fatal("old executor took new claim", err)
	}
}
