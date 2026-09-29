package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOAuthResponseStorageCrash(t *testing.T) {
	path, s, c := oauthDispatchFixture(t)
	ctx := context.Background()
	if _, err := s.db.Exec(`CREATE TRIGGER fail_response BEFORE INSERT ON studio_http_responses BEGIN SELECT RAISE(ABORT,'simulated storage loss'); END`); err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; _, _ = w.Write([]byte(codecStream())) }))
	defer server.Close()
	e := newTestCodexExecutor(s, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { return nil }, Settle: func(context.Context, CallOperation, DispatchEvidence) error {
		t.Fatal("unsaved response settled")
		return nil
	}})
	e.transport.endpoint = server.URL
	out, err := e.Dispatch(ctx, c)
	if err == nil || calls != 1 {
		t.Fatal("storage failure", err)
	}
	s.Shutdown()
	if err = s.db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	e.store = s
	if _, err = e.Dispatch(ctx, c); err == nil || calls != 1 {
		t.Fatal("storage loss replay", err)
	}
	saved, err := s.DispatchEvidence(ctx, c.Lane, c.Run, out.Dispatch)
	if err != nil || saved.Invocation.Result.Terminal.Effect != "" || saved.Invocation.NoDispatch {
		t.Fatal("lost response invented terminal", err)
	}
	var raw []byte
	if err = s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var budget BudgetSummary
	if err = json.Unmarshal(raw, &budget); err != nil || len(budget.InvocationMeters) != 0 {
		t.Fatal("meter committed without evidence", err)
	}
}
