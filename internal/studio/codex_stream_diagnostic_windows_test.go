package studio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestCodexHTTP200StreamDiagnosticSurvivesReopen(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"r\",\"status\":\"in_progress\"}}\n\ndata: {\"type\":\"unrecognized-private-event\"}\n\n")
	}))
	defer server.Close()
	e := newTestCodexExecutor(s, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { return nil }, Settle: func(context.Context, CallOperation, DispatchEvidence) error { return nil }})
	e.transport.endpoint = server.URL
	out, err := e.Dispatch(context.Background(), c)
	if err == nil || out.Status != 200 || out.OAuth.StreamFailure == nil || out.Invocation.NoDispatch {
		t.Fatal("200 failure not retained", err)
	}
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := reopened.DispatchEvidence(context.Background(), c.Lane, c.Run, out.Dispatch)
	if err != nil || !reflect.DeepEqual(saved.OAuth.StreamFailure, out.OAuth.StreamFailure) {
		t.Fatal("diagnostic lost on reopen", err)
	}
	if saved.Invocation.Result.Terminal.Effect != "" || len(saved.Invocation.Events) != 0 {
		t.Fatal("failure promoted to terminal")
	}
	e.store = reopened
	if _, err = e.Dispatch(context.Background(), c); err == nil || calls != 1 {
		t.Fatal("unknown stream resent")
	}
}
