package studio

import (
	"context"
	"strings"
	"testing"
)

func TestRunLogPageBundlesBodyAndRefreshesReceipts(t *testing.T) {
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
	first, err := s.QueryRunLogPage(ctx, c.Lane, c.Run, 0, nil, 4<<20)
	if err != nil || len(first.Logs) != 1 || first.Logs[0].Response {
		t.Fatal(first, err)
	}
	intent.OAuth.ProtectedPrivate = []byte("private-wire")
	intent.OAuth.Request.Instructions = []string{"private-instruction"}
	intent.OAuth.Result = InvocationResult{Invocation: intent.Dispatch, Content: []InvocationContent{{Role: "assistant", Text: strings.Repeat("public output", 1000)}}}
	if err = s.saveDispatch(ctx, intent); err != nil {
		t.Fatal(err)
	}
	// Even a body larger than the target is delivered whole and advances the cursor.
	page, err := s.QueryRunLogPage(ctx, c.Lane, c.Run, first.Next, nil, 64)
	if err != nil || len(page.Logs) != 1 || !page.Logs[0].Response || page.Next <= first.Next {
		t.Fatal(page, err)
	}
	refresh, err := s.QueryRunLogPage(ctx, c.Lane, c.Run, page.Next, []string{intent.Dispatch}, 4<<20)
	if err != nil || len(refresh.Logs) != 1 || refresh.Refreshed != 1 {
		t.Fatal(refresh, err)
	}
	if _, err = s.QueryRunLogPage(ctx, c.Lane, c.Run, page.Next, []string{"foreign"}, 4<<20); err == nil {
		t.Fatal("foreign dispatch accepted")
	}
}
