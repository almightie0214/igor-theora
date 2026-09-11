package studio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestCodexHTTPErrorDurableUnknownReopen(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	ctx := context.Background()
	calls, settled := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":{"type":"invalid_request_error","code":"invalid_value","param":"tools[0].name"}}`)
	}))
	defer server.Close()
	e := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(_ context.Context, _ ReservationResult, out DispatchEvidence) error {
		settled++
		if out.OAuth.NoDispatch || out.OAuth.Result.Terminal.Effect != "" || out.OAuth.HTTPError == nil {
			t.Error("diagnostic erased unknown effect")
		}
		return nil
	}})
	e.transport.endpoint = server.URL
	out, err := e.Dispatch(ctx, c)
	if err == nil || calls != 1 || settled != 1 {
		t.Fatal("failed call not preserved", err)
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := reopened.DispatchEvidence(ctx, c.Lane, c.Run, out.Dispatch)
	if err != nil || !reflect.DeepEqual(saved.OAuth.HTTPError, out.OAuth.HTTPError) {
		t.Fatal("diagnostic not durable", err)
	}
	e.store = reopened
	if _, err = e.Dispatch(ctx, c); err == nil || calls != 1 {
		t.Fatal("unknown call resent")
	}
}
