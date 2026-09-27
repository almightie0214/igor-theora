package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestLaterTurnSelectionFailureBecomesAccountUnavailable(t *testing.T) {
	for _, reason := range []string{"account_authentication_required", "capacity_wait"} {
		t.Run(reason, func(t *testing.T) { assertLaterSelectionStop(t, reason) })
	}
}

func assertLaterSelectionStop(t *testing.T, reason string) {
	t.Helper()
	s, c, reserve := productionRouteSetup(t, false)
	ctx := context.Background()
	capacityQueries := 0
	reserve.Availability = func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		capacityQueries++
		if reason == "capacity_wait" && capacityQueries > 1 {
			return SelectionCapacity{Available: false, Used: 2, Capacity: 2}, nil
		}
		return SelectionCapacity{Available: true, Capacity: 2}, nil
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls++; fmt.Fprint(w, codecStream()) }))
	defer server.Close()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error {
		if reason == "account_authentication_required" {
			_, err := s.AccountLifecycle(ctx, AccountLifecycleCommand{Command: "disconnect-after-turn", ID: c.Prepared.ID, ExpectedRevision: c.Prepared.Revision, Action: "disconnect"})
			return err
		}
		return nil
	}})
	executor.transport.endpoint = server.URL
	r, err := NewAgentExecutor(s, reserve).ExecuteCodex(ctx, LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}, executor)
	if err != nil || r.Outcome != "account_unavailable" || calls != 1 {
		t.Fatal("later failure changed fence or sent again", r.Outcome, calls, err)
	}
	assertLaterSelectionObservation(t, s, c, reason)
}

func assertLaterSelectionObservation(t *testing.T, s *Store, c CodexDispatchCommand, reason string) {
	t.Helper()
	page, err := s.QueryExecution(context.Background(), c.Lane.Room.Project, 0, 100)
	if err != nil || len(page.Runs) != 1 {
		t.Fatal(page, err)
	}
	observed := page.Runs[0].SelectionFailures
	want := RunSelectionObservation{Invocation: fmt.Sprintf("%s-inv-2", c.Run), AccountName: "one", AccountRef: string(c.Prepared.ID), Reason: reason}
	if !slices.Contains(observed, want) {
		t.Fatal("lost exact later invocation reason", observed)
	}
	var terminal []byte
	var result LoopResult
	if err = s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, c.Run).Scan(&terminal); err != nil || json.Unmarshal(terminal, &result) != nil || result.Outcome != "account_unavailable" {
		t.Fatal("account blocker did not seal the no-send outcome", result, err)
	}
}

func TestPreparationReasonFromActualAccountAndCapacity(t *testing.T) {
	for _, reason := range []string{"account_authentication_required", "capacity_wait"} {
		t.Run(reason, func(t *testing.T) { assertPreparationAccountUnavailable(t, reason) })
	}
}

func assertPreparationAccountUnavailable(t *testing.T, reason string) {
	t.Helper()
	s, c, port := unavailablePreparationFixture(t, reason)
	ctx := t.Context()
	http := newTestCodexExecutor(s, fixtureDispatchPort{})
	result, err := NewAgentExecutor(s, port).ExecuteCodex(ctx, LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}, http)
	if err != nil || result.Outcome != "account_unavailable" {
		t.Fatal(result, err)
	}
	view, err := s.ContextHead(ctx, c.Lane, c.Run)
	if err != nil || !slices.Contains(view.PreparationReasons, reason) {
		t.Fatal(view, err)
	}
	page, err := s.QueryExecution(ctx, c.Lane.Room.Project, 0, 100)
	if err != nil || len(page.Runs) != 1 || !reflect.DeepEqual(page.Runs[0].PreparationReasons, view.PreparationReasons) {
		t.Fatal(page, err)
	}
	if page.Runs[0].Loop == nil || page.Runs[0].Loop.State != "terminal" || page.Runs[0].Loop.Wait != nil {
		t.Fatal("account exhaustion became a wait", page.Runs[0].Loop)
	}
	want := RunSelectionObservation{Invocation: fmt.Sprintf("%s-inv-1", c.Run), AccountName: "one", AccountRef: string(c.Prepared.ID), Reason: reason}
	if !slices.Contains(page.Runs[0].SelectionFailures, want) {
		t.Fatal("account blocker missing", page.Runs[0].SelectionFailures)
	}
	var intents int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_http_intents`).Scan(&intents); err != nil || intents != 0 {
		t.Fatal("preparation dispatched", intents, err)
	}
}

func unavailablePreparationFixture(t *testing.T, reason string) (*Store, CodexDispatchCommand, ReservationPort) {
	t.Helper()
	s, c, port := productionRouteSetup(t, false)
	if reason == "account_authentication_required" {
		if _, err := s.AccountLifecycle(t.Context(), AccountLifecycleCommand{Command: "disconnect-fixture", ID: c.Prepared.ID, ExpectedRevision: c.Prepared.Revision, Action: "disconnect"}); err != nil {
			t.Fatal(err)
		}
	} else {
		port.Availability = func(context.Context, SelectionRoute) (SelectionCapacity, error) {
			return SelectionCapacity{Used: 2, Capacity: 2}, nil
		}
	}
	return s, c, port
}

func TestSelectionPreservesEachAccountBlocker(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "selection.sqlite"))
	c, port := selectionFixture(t, s, false)
	ctx := t.Context()
	account, err := s.Account(ctx, "account-b")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AccountLifecycle(ctx, AccountLifecycleCommand{Command: "disconnect-b", ID: account.ID, ExpectedRevision: account.Revision, Action: "disconnect"}); err != nil {
		t.Fatal(err)
	}
	port.Availability = func(_ context.Context, route SelectionRoute) (SelectionCapacity, error) {
		return SelectionCapacity{Available: route.Account != "account-a", Capacity: 2}, nil
	}
	_, _, err = s.SelectCall(ctx, c, port)
	if !errors.Is(err, ErrAccountUnavailable) {
		t.Fatal(err)
	}
	blockers := selectionFailureBlockers(err)
	for _, want := range []AccountSelectionBlocker{
		{AccountName: "account-a", AccountRef: "account-a", Reason: "capacity_wait"},
		{AccountName: "account-b", AccountRef: "account-b", Reason: "account_authentication_required"},
	} {
		if !slices.Contains(blockers, want) {
			t.Fatal("missing account blocker", want, blockers)
		}
	}
}

func TestSelectionNamesQuarantinedCapacity(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "selection.sqlite"))
	c, port := selectionFixture(t, s, true)
	port.Availability = func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		return SelectionCapacity{Used: 1, Capacity: 1, Quarantined: 1}, nil
	}
	_, _, err := s.SelectCall(t.Context(), c, port)
	if !errors.Is(err, ErrAccountUnavailable) {
		t.Fatal(err)
	}
	reasons := selectionFailureReasons(err)
	for _, want := range []string{"capacity_wait", "settlement_confirmation_required"} {
		if !slices.Contains(reasons, want) {
			t.Fatal("missing quarantined capacity reason", want, reasons)
		}
	}
}
