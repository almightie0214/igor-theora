//go:build theora_fixture && windows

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
