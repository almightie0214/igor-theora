package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExecutionProjectionActualDispatch(t *testing.T) {
	path, s, c := oauthDispatchFixture(t)
	ctx := context.Background()
	before := executionDispatchPage(t, s, c, 0)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		intent := executionDispatchPage(t, s, c, before.Next)
		if intent.Revision == before.Revision || len(intent.Events) != 1 {
			t.Error("durable intent missing from projection", intent)
		}
		_, _ = w.Write([]byte(codecStream()))
	}))
	defer server.Close()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	out, err := executor.Dispatch(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	after := executionDispatchPage(t, s, c, before.Next)
	assertDispatchProjection(t, before, after, out)
	s.Shutdown()
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	executor.store = s
	replay := executionDispatchPage(t, s, c, before.Next)
	if replay.Revision != after.Revision || replay.Next != after.Next {
		t.Fatal("reopen lost evidence", replay)
	}
	caught := executionDispatchPage(t, s, c, after.Next)
	if len(caught.Events) != 0 || caught.Revision != after.Revision {
		t.Fatal("acknowledged events replayed", caught)
	}
	if _, err := executor.Dispatch(ctx, c); err == nil || calls != 1 {
		t.Fatal("duplicate dispatch", err, calls)
	}
}

func TestExecutionProjectionResponseAtomicity(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	ctx := context.Background()
	if _, err := s.db.Exec(`CREATE TRIGGER reject_projection_usage BEFORE INSERT ON studio_run_evidence WHEN NEW.kind='usage' BEGIN SELECT RAISE(ABORT,'fixture rejection'); END`); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(codecStream())) }))
	defer server.Close()
	settlements := 0
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { settlements++; return nil }})
	executor.transport.endpoint = server.URL
	if _, err := executor.Dispatch(ctx, c); err == nil {
		t.Fatal("projection failure was ignored")
	}
	page := executionDispatchPage(t, s, c, 0)
	if len(page.Events) != 1 || !strings.HasSuffix(page.Events[0].Reference, "/intent") || settlements != 0 {
		t.Fatal("partial response published", page, settlements)
	}
	var responses int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_http_responses`).Scan(&responses); err != nil || responses != 0 {
		t.Fatal("response survived failed projection", responses, err)
	}
	assertOAuthBudgetReceipt(t, s, c, false, false)
}

func assertOAuthProjectionPhases(t *testing.T, s *Store, c CodexDispatchCommand, noDispatch bool) {
	t.Helper()
	page := executionDispatchPage(t, s, c, 0)
	want := 3
	if noDispatch {
		want = 2
	}
	if len(page.Events) != want {
		t.Fatal("lost dispatch phases", page.Events)
	}
	if !strings.HasSuffix(page.Events[0].Reference, "/intent") || !strings.HasSuffix(page.Events[1].Reference, "/response") {
		t.Fatal("wrong phase order", page.Events)
	}
	if !noDispatch && page.Events[2].Kind != EvidenceUsage {
		t.Fatal("missing usage observation", page.Events)
	}
}

func executionDispatchPage(t *testing.T, s *Store, c CodexDispatchCommand, after int64) ExecutionQuery {
	t.Helper()
	page, err := s.QueryExecution(context.Background(), c.Lane.Room.Project, after, 100)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func assertDispatchProjection(t *testing.T, before, after ExecutionQuery, out DispatchEvidence) {
	t.Helper()
	if after.Revision == before.Revision || after.HighWater <= before.HighWater || len(after.Events) != 3 {
		t.Fatal("dispatch/usage not projected", after)
	}
	for i, event := range after.Events {
		kind := EvidenceInvocation
		if i == 2 {
			kind = EvidenceUsage
		}
		if event.Kind != kind || event.Invocation != out.OAuth.Request.ID || event.Digest == [32]byte{} {
			t.Fatal("wrong evidence", event)
		}
	}
	raw, _ := json.Marshal(after)
	for _, secret := range []string{"fixture-access", "Authorization", "ClaimToken", "encrypted_content"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("private dispatch material exposed", secret)
		}
	}
}
