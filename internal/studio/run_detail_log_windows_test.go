package studio

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestRunDetailLogPrivateBoundary(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	ctx := context.Background()
	wire, err := EncodeCodexInvocation(c.Request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, intent, err := s.beginOAuthDispatch(ctx, c, wire)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := s.QueryRunLog(ctx, c.Lane, c.Run, intent.Dispatch)
	if err != nil || pending.Response {
		t.Fatal(pending, err)
	}
	intent.OAuth.ProtectedPrivate = []byte("private-wire")
	intent.Invocation.Request.Instructions = []string{"private-instruction"}
	intent.Invocation.Events = []InvocationEvent{{ID: "event", Invocation: intent.Dispatch, Sequence: 1, Kind: "text", Delta: "public output"}}
	intent.Invocation.Result = InvocationResult{Invocation: intent.Dispatch, Content: []InvocationContent{{ID: "text", Kind: "text", Role: "assistant", Text: "public output"}}}
	if err = s.saveDispatch(ctx, intent); err != nil {
		t.Fatal(err)
	}
	got, err := s.QueryRunLog(ctx, c.Lane, c.Run, intent.Dispatch)
	if err != nil || !got.Response || len(got.Events) != 1 {
		t.Fatal(got, err)
	}
	raw, _ := json.Marshal(got)
	for _, secret := range []string{"private-wire", "private-instruction", "ProtectedPrivate", "Grant", "Request"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("private log material leaked", secret)
		}
	}
	if _, err = s.QueryRunLog(ctx, c.Lane, "foreign", intent.Dispatch); err == nil {
		t.Fatal("foreign dispatch read")
	}
}
