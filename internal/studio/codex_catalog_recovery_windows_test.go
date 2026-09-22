//go:build theora_fixture && windows

package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCodexCatalogRefreshPreservesNoSendCause(t *testing.T) {
	s, c, port := productionRouteSetup(t, false)
	ctx := context.Background()
	original := withdrawCatalogAfterSelection(t, s, &port)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		fmt.Fprint(w, nativeFinalStream())
	}))
	defer server.Close()
	http := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	http.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, port)
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}
	first, err := agent.ExecuteCodex(ctx, command, http)
	if !errors.Is(err, ErrRunWaiting) || first.Outcome != "waiting" || calls != 0 {
		t.Fatal("retired model was sent or sealed as completion", first.Outcome, calls, err)
	}
	page, err := s.QueryExecution(ctx, c.Lane.Room.Project, 0, 10)
	if err != nil || len(page.Runs) != 1 || page.Runs[0].Loop == nil || page.Runs[0].Loop.Wait == nil {
		t.Fatal("wait observation missing", err)
	}
	if page.Runs[0].Loop.Wait.Cause != "model_capability_options_unavailable" {
		t.Fatal("wait lost its catalog cause", page.Runs[0].Loop.Wait)
	}
	restored := original
	restored.Revision, restored.ObservedAt = "catalog-restored", time.Now()
	if err := s.recordCatalog(ctx, restored); err != nil {
		t.Fatal(err)
	}
	result, err := agent.ExecuteCodex(ctx, command, http)
	if err != nil || result.Outcome != "model_capability_options_unavailable" || calls != 0 {
		t.Fatal("the refused call was resent or lost its terminal cause", result.Outcome, calls, err)
	}
}

func withdrawCatalogAfterSelection(t *testing.T, s *Store, port *ReservationPort) CatalogObservation {
	t.Helper()
	ctx := t.Context()
	choice, err := s.RoleAccounts(ctx)
	if err != nil || len(choice.Accounts) != 1 {
		t.Fatal(choice, err)
	}
	var original CatalogObservation
	if err := s.readObservation(ctx, "catalog", choice.Accounts[0].CatalogRevision, &original); err != nil {
		t.Fatal(err)
	}
	availability := port.Availability
	injected := false
	port.Availability = func(ctx context.Context, route SelectionRoute) (SelectionCapacity, error) {
		if !injected {
			injected = true
			retired := original
			retired.Revision, retired.ObservedAt = "catalog-withdrawn", time.Now()
			retired.Models = append([]CatalogModel(nil), original.Models...)
			retired.Models[0].ID = "different-model"
			if err := s.recordCatalog(ctx, retired); err != nil {
				return SelectionCapacity{}, err
			}
		}
		return availability(ctx, route)
	}
	return original
}

func TestCodexUnsupportedSelectionLeavesAvailabilityWait(t *testing.T) {
	for _, afterTool := range []bool{false, true} {
		t.Run(fmt.Sprintf("after-tool-%t", afterTool), func(t *testing.T) {
			s, c, port := productionRouteSetup(t, false)
			withdraw := func() {
				accounts, err := s.RoleAccounts(t.Context())
				if err != nil || len(accounts.Accounts) != 1 {
					t.Fatal(accounts, err)
				}
				var catalog CatalogObservation
				if err := s.readObservation(t.Context(), "catalog", accounts.Accounts[0].CatalogRevision, &catalog); err != nil {
					t.Fatal(err)
				}
				catalog.Revision, catalog.ObservedAt = "unsupported-before-selection", time.Now()
				catalog.Models[0].ID = "replacement-model"
				if err := s.recordCatalog(t.Context(), catalog); err != nil {
					t.Fatal(err)
				}
			}
			if !afterTool {
				withdraw()
			}
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				fmt.Fprint(w, codecStream())
			}))
			defer server.Close()
			executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error {
				if afterTool {
					withdraw()
				}
				return nil
			}})
			executor.transport.endpoint = server.URL
			command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}
			result, err := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), command, executor)
			wantCalls := 0
			if afterTool {
				wantCalls = 1
			}
			if err != nil || result.Outcome != "model_capability_options_unavailable" || calls != wantCalls {
				t.Fatalf("unsupported selection did not become a resumable owner stop: outcome=%s sends=%d err=%v", result.Outcome, calls, err)
			}
			if result.Budget == nil || !runBudgetSettled(*result.Budget) {
				t.Fatal("selection refusal lost settled usage")
			}
			if afterTool && len(result.Calls) != 1 {
				t.Fatal("completed Tool receipt lost", result.Calls)
			}
			replay, err := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), command, executor)
			if err != nil || replay.Outcome != result.Outcome || calls != wantCalls {
				t.Fatal("refusal replay sent again", replay.Outcome, calls, err)
			}
		})
	}
}

func TestCodexUnsupportedSelectionAfterReservedCapacityWait(t *testing.T) {
	s, c, port := productionRouteSetup(t, false)
	port.Reserve = func(_ context.Context, binding CallBinding, _ CallExecutionClaim) (ReservationResult, error) {
		return ReservationResult{Binding: binding, Reason: "capacity_wait"}, nil
	}
	executor := newTestCodexExecutor(s, fixtureDispatchPort{})
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}
	first, err := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), command, executor)
	if !errors.Is(err, ErrRunWaiting) || first.Outcome != "waiting" {
		t.Fatal("missing durable capacity wait", first.Outcome, err)
	}
	withdrawSelectionModel(t, s)
	r, err := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), command, executor)
	if err != nil || r.Outcome != "model_capability_options_unavailable" {
		t.Fatal("previous no-reservation attempt blocked route correction", r.Outcome, err)
	}
	var selections, sends int
	if err := s.db.QueryRow(`SELECT (SELECT count(*) FROM studio_selections WHERE run_id=?),(SELECT count(*) FROM studio_http_intents WHERE run_id=?)`, c.Run, c.Run).Scan(&selections, &sends); err != nil || selections != 1 || sends != 0 {
		t.Fatal("capacity receipt was lost or model sent", selections, sends, err)
	}
}

func withdrawSelectionModel(t *testing.T, s *Store) {
	t.Helper()
	accounts, err := s.RoleAccounts(t.Context())
	if err != nil || len(accounts.Accounts) != 1 {
		t.Fatal(accounts, err)
	}
	var catalog CatalogObservation
	if err := s.readObservation(t.Context(), "catalog", accounts.Accounts[0].CatalogRevision, &catalog); err != nil {
		t.Fatal(err)
	}
	catalog.Revision, catalog.ObservedAt = "selection-model-withdrawn", time.Now()
	catalog.Models[0].ID = "replacement-model"
	if err := s.recordCatalog(t.Context(), catalog); err != nil {
		t.Fatal(err)
	}
}

func TestSelectionRefusalReplaysAfterTerminalWriteLoss(t *testing.T) {
	s, c, port := productionRouteSetup(t, false)
	withdrawSelectionModel(t, s)
	if _, err := s.db.Exec(`CREATE TRIGGER refuse_terminal BEFORE UPDATE OF result ON studio_loops WHEN NEW.result IS NOT NULL BEGIN SELECT RAISE(ABORT,'fixture terminal persistence failed'); END`); err != nil {
		t.Fatal(err)
	}
	executor := newTestCodexExecutor(s, fixtureDispatchPort{})
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}
	current := recoveryClaimFixture(t, s, &command, &port)
	result, err := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), command, executor)
	if err == nil || result.Outcome == "model_capability_options_unavailable" {
		t.Fatal("failed terminal write advertised a settled stop", result.Outcome, err)
	}
	head, err := s.ContextHead(t.Context(), c.Lane, c.Run)
	if err != nil || head.Rejected == nil || !head.Rejected.Selection {
		t.Fatal("original selection refusal was not retained", err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER refuse_terminal`); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(t.Context(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	executor.store = reopened
	nextRecoveryClaim(&command, current)
	assertSelectionRefusalProtection(t, reopened, command, port, executor)
	nextRecoveryClaim(&command, current)
	recovered, err := NewAgentExecutor(reopened, port).ExecuteCodex(t.Context(), command, executor)
	if err != nil || recovered.Outcome != "model_capability_options_unavailable" || recovered.ContextView != head.ID {
		t.Fatal("reopen did not consume the exact refusal", recovered.Outcome, err)
	}
	var sends int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_http_intents WHERE run_id=?`, c.Run).Scan(&sends); err != nil || sends != 0 {
		t.Fatal("refusal recovery sent a model call", sends, err)
	}
}

func assertSelectionRefusalProtection(t *testing.T, s *Store, command LoopCommand, port ReservationPort, executor *CodexExecutor) {
	t.Helper()
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := NewAgentExecutor(s, port).ExecuteCodex(cancelled, command, executor); err == nil {
		t.Fatal("cancelled refusal recovery completed")
	}
	var raw []byte
	if err := s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, command.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var budget BudgetSummary
	if err := json.Unmarshal(raw, &budget); err != nil {
		t.Fatal(err)
	}
	budget.UnsettledEffects = []string{"fixture-unsettled-process"}
	budget.Unsettled = []string{"fixture-unknown-usage"}
	if err := s.recordBudget(t.Context(), command.Run, budget); err != nil {
		t.Fatal(err)
	}
	if _, err := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), command, executor); err == nil {
		t.Fatal("unknown effect was cleared by selection refusal")
	}
	var terminal []byte
	if err := s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, command.Run).Scan(&terminal); err != nil || len(terminal) != 0 {
		t.Fatal("protected recovery persisted a terminal", err)
	}
	// Resolve only the uncertainty injected by this isolated fixture.
	if err := s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, command.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &budget); err != nil || len(budget.UnsettledEffects) != 1 || len(budget.Unsettled) != 1 {
		t.Fatal("unknown evidence changed", err)
	}
	budget.UnsettledEffects = nil
	budget.Unsettled = nil
	if err := s.recordBudget(t.Context(), command.Run, budget); err != nil {
		t.Fatal(err)
	}
}
