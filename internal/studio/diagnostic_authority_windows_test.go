package studio

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDiagnosticKindCannotSettleQuotaFailure(t *testing.T) {
	s, c, port := automaticRuntime(t)
	observedAccount(t, s, "independent", "independent-workspace")
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(429)
		fmt.Fprint(w, `{"error":{"code":"insufficient_quota"}}`)
	}))
	defer server.Close()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, port)
	result, err := agent.ExecuteCodex(context.Background(), c, executor)
	if !errors.Is(err, ErrRunWaiting) || len(result.Dispatches) != 1 {
		t.Fatal(result.Outcome, err)
	}
	event := EvidenceCommand{Lane: c.Lane, Run: c.Run, Command: "fake-settlement", Kind: "quota_settlement", Invocation: string(c.Run) + "-inv-1", Reference: "diagnostic-only", Digest: sha256.Sum256([]byte("not authority"))}
	if _, err := s.appendEvidence(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if _, err := agent.ExecuteCodex(context.Background(), c, executor); !errors.Is(err, ErrRunWaiting) || calls != 1 {
		t.Fatal("diagnostic authorized another send", calls, err)
	}
	var settlements int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE kind='confirmation'`).Scan(&settlements); err != nil || settlements != 0 {
		t.Fatal("diagnostic became canonical settlement", settlements, err)
	}
}
