package studio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCodexTerminalPersistenceFailureRemainsInterrupted(t *testing.T) {
	s, c, port := productionRouteSetup(t, false)
	_, err := s.db.Exec(`CREATE TRIGGER fixture_reject_terminal BEFORE UPDATE OF result ON studio_loops BEGIN SELECT RAISE(FAIL,'fixture terminal persistence unavailable'); END`)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, nativeFinalStream()) }))
	defer server.Close()
	executor := NewCodexExecutor(s, DispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, nil, port)
	r, err := agent.ExecuteCodex(context.Background(), LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}, executor)
	if err == nil || r.Outcome != "interrupted" || r.Output != nil {
		t.Fatalf("unpersisted terminal exposed: outcome=%s output=%v err=%v", r.Outcome, r.Output != nil, err)
	}
}
