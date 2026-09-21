//go:build theora_fixture && windows

package studio

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCodexUnclassifiedDispatchErrorNeedsInvestigation(t *testing.T) {
	s, c, reserve := productionRouteSetup(t, false)
	calls, settled := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	defer server.Close()
	http := newTestCodexExecutor(s, fixtureDispatchPort{
		Validate: func(context.Context, ReservationResult) error { return ErrConflict },
		Settle: func(_ context.Context, _ ReservationResult, evidence DispatchEvidence) error {
			if evidence.OAuth == nil || !evidence.OAuth.NoDispatch {
				t.Error("failed local validation was sent")
			}
			settled++
			return nil
		},
	})
	http.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, reserve)
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}
	result, err := agent.ExecuteCodex(context.Background(), command, http)
	if !errors.Is(err, ErrConflict) || result.Outcome != "runtime_state_conflict" || calls != 0 || settled != 1 || result.Budget == nil {
		t.Fatal("generic dispatch error entered a permanent wait or lost its no-send receipt", result.Outcome, calls, settled, err)
	}
	assertRuntimeInvestigation(t, s, c, agent, http, command, result, &calls, &settled)
}

func TestDispatchEvidencePersistenceFailureKeepsUnknownFence(t *testing.T) {
	for _, noSend := range []bool{false, true} {
		t.Run(map[bool]string{false: "after-send", true: "before-send"}[noSend], func(t *testing.T) {
			s, c, reserve := productionRouteSetup(t, false)
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				_, _ = w.Write([]byte(codecStream()))
			}))
			defer server.Close()
			if _, err := s.db.Exec(`CREATE TRIGGER fail_dispatch_response BEFORE INSERT ON studio_http_responses WHEN NEW.kind='response' BEGIN SELECT RAISE(FAIL,'fixture response persistence failure'); END`); err != nil {
				t.Fatal(err)
			}
			http := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error {
				if noSend {
					return ErrConflict
				}
				return nil
			}})
			http.transport.endpoint = server.URL
			agent := NewAgentExecutor(s, reserve)
			command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}
			result, err := agent.ExecuteCodex(context.Background(), command, http)
			if !errors.Is(err, ErrRunWaiting) || result.Outcome != "waiting" || calls != map[bool]int{false: 1, true: 0}[noSend] {
				t.Fatal("failed response persistence lost the unknown fence", result.Outcome, calls, err)
			}
			page, queryErr := s.QueryExecution(context.Background(), c.Lane.Room.Project, 0, 10)
			if queryErr != nil || len(page.Runs) != 1 || page.Runs[0].Loop == nil || page.Runs[0].Loop.State == "terminal" || page.Runs[0].Loop.Wait == nil {
				t.Fatal("failed response persistence was marked settled", queryErr, page.Runs)
			}
		})
	}
}

func assertRuntimeInvestigation(t *testing.T, s *Store, c CodexDispatchCommand, agent *AgentExecutor, http *CodexExecutor, command LoopCommand, result LoopResult, calls, settled *int) {
	t.Helper()
	page, err := s.QueryExecution(context.Background(), c.Lane.Room.Project, 0, 10)
	if err != nil || len(page.Runs) != 1 || page.Runs[0].Loop == nil || page.Runs[0].Loop.State != "terminal" || page.Runs[0].Loop.Phase != "dispatch" || page.Runs[0].Loop.Wait != nil {
		t.Fatal("runtime investigation lacks the failed stage", err)
	}
	replay, err := agent.ExecuteCodex(context.Background(), command, http)
	if err != nil || replay.Outcome != result.Outcome || *calls != 0 || *settled != 1 {
		t.Fatal("reopen repeated a proven no-send operation", replay.Outcome, *calls, *settled, err)
	}
}
