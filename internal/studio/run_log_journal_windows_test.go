package studio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOAuthDispatchPersistsPublicPrefixBeforeCanonicalResponse(t *testing.T) {
	path, store, command := oauthDispatchFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, codecStream())
		fmt.Fprint(w, "data: {")
	}))
	defer server.Close()
	executor := newTestCodexExecutor(store, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	out, err := executor.Dispatch(t.Context(), command)
	if err == nil || out.Dispatch == "" {
		t.Fatal("corrupt tail completed", out, err)
	}
	through := runLogHighWater(t, store)
	before, err := store.ReplayRunLog(t.Context(), command.Lane, command.Run, 0, through, MaxRunLogBatchBytes)
	if err != nil || len(before) == 0 {
		t.Fatal("committed prefix unavailable", before, err)
	}
	canonical, response, err := store.dispatchEvidence(t.Context(), command.Lane, command.Run, out.Dispatch)
	if err != nil || !response || canonical.OAuth == nil || canonical.OAuth.StreamFailure == nil || canonical.OAuth.Result.Invocation != "" {
		t.Fatal("partial prefix became canonical success", canonical, response, err)
	}
	store.Shutdown()
	if err = store.db.Close(); err != nil {
		t.Fatal(err)
	}
	_, reopened := openJournal(t, path)
	after, err := reopened.ReplayRunLog(t.Context(), command.Lane, command.Run, 0, through, MaxRunLogBatchBytes)
	if err != nil || len(after) != len(before) {
		t.Fatal("reopen lost committed prefix", len(before), len(after), err)
	}
}

func runLogHighWater(t *testing.T, store *Store) int64 {
	t.Helper()
	var high int64
	if err := store.db.QueryRow(`SELECT COALESCE(MAX(sequence),0) FROM studio_run_log_observations`).Scan(&high); err != nil {
		t.Fatal(err)
	}
	return high
}
