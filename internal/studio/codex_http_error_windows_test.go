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
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":{"type":"invalid_request_error","code":"invalid_value","param":"tools[0].name"}}`)
	}))
	defer server.Close()
	e := NewCodexExecutor(s)
	e.transport.endpoint = server.URL
	out, err := e.Dispatch(ctx, c)
	if err == nil || calls != 1 {
		t.Fatal("failed call not preserved", err)
	}
	if out.Invocation.NoDispatch || out.Invocation.Result.Terminal.Effect != "" || out.OAuth.HTTPError == nil {
		t.Fatal("diagnostic erased the original unknown effect")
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
