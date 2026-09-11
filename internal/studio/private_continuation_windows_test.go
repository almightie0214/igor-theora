package studio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPrivateContinuationScopeAndReopen(t *testing.T) {
	path, s, c := oauthDispatchFixture(t)
	ctx := context.Background()
	stream := "data: {\"type\":\"response.created\",\"response\":{\"id\":\"r\",\"status\":\"in_progress\"}}\n\n" +
		`data: {"type":"response.output_item.added","output_index":0,"item":{"id":"p","type":"reasoning"}}` + "\n\n" +
		`data: {"type":"response.output_item.done","output_index":0,"item":{"id":"p","type":"reasoning","encrypted_content":"opaque","summary":[]}}` + "\n\n" +
		`data: {"type":"response.completed","response":{"id":"r","status":"completed","output":[{"id":"p","type":"reasoning","encrypted_content":"opaque","summary":[]}]}}` + "\n\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(stream)) }))
	defer server.Close()
	e := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	e.transport.endpoint = server.URL
	out, err := e.Dispatch(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	if err = s.db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	material, err := s.CodexContinuation(ctx, c.Lane, c.Run, out.Dispatch, c.Request.Scope)
	if err != nil || len(material) != 1 {
		t.Fatalf("restore: %v count=%d", err, len(material))
	}
	for _, dimension := range []string{"provider", "principal", "model", "protocol"} {
		scope := c.Request.Scope
		switch dimension {
		case "provider":
			scope.Provider = "foreign"
		case "principal":
			scope.Principal = "foreign"
		case "model":
			scope.Model = "foreign"
		case "protocol":
			scope.Protocol = "foreign"
		}
		if _, err = s.CodexContinuation(ctx, c.Lane, c.Run, out.Dispatch, scope); err == nil {
			t.Fatal(dimension)
		}
	}
	lane := c.Lane
	lane.Agent = "foreign"
	if _, err = s.CodexContinuation(ctx, lane, c.Run, out.Dispatch, c.Request.Scope); err == nil {
		t.Fatal("foreign lane")
	}
}
