package studio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLoopCrashAfterToolReceiptNeedsNoWaitRegistration(t *testing.T) {
	s, c, port := automaticRuntime(t)
	current := recoveryClaimFixture(t, s, &c, &port)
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
	http := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }})
	http.transport.endpoint = server.URL
	if _, err := s.db.Exec(`CREATE TRIGGER interrupt_checkpoint BEFORE INSERT ON studio_progress BEGIN SELECT RAISE(ABORT,'crash after tool result'); END`); err != nil {
		t.Fatal(err)
	}
	first, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), c, http)
	if !errors.Is(err, ErrRunWaiting) || calls != 1 {
		t.Fatal(first.Outcome, calls, err)
	}
	var tools int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, c.Run).Scan(&tools); err != nil || tools != 1 {
		t.Fatal(tools, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER interrupt_checkpoint`); err != nil {
		t.Fatal(err)
	}
	nextRecoveryClaim(&c, current)
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	http.store = reopened
	result, err := NewAgentExecutor(reopened, port).ExecuteCodex(context.Background(), c, http)
	if err != nil || result.Outcome != "completed" || calls != 2 || result.Budget.Steps != 2 {
		t.Fatal(result.Outcome, calls, err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, c.Run).Scan(&tools); err != nil || tools != 1 {
		t.Fatal("repeated Tool", tools, err)
	}
}
