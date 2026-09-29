package studio

import (
	"context"
	"testing"
)

func TestRunDetailResponseDisposition(t *testing.T) {
	for _, kind := range []string{"pending", "no_dispatch", "decode_failure", "normal"} {
		t.Run(kind, func(t *testing.T) {
			_, s, c := oauthDispatchFixture(t)
			ctx := context.Background()
			wire, err := EncodeCodexInvocation(c.Request, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			_, d, err := s.beginOAuthDispatch(ctx, c, wire)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "no_dispatch":
				d.Invocation.NoDispatch = true
			case "decode_failure":
				d.OAuth.StreamFailure = &CodexStreamFailure{Phase: "frame_parse", Category: "invalid", Reason: "invalid_json"}
			case "normal":
				d.Invocation.Result = InvocationResult{Invocation: d.Dispatch}
			}
			if kind != "pending" {
				if err := s.saveDispatch(ctx, d); err != nil {
					t.Fatal(err)
				}
			}
			got, err := s.QueryRunLog(ctx, c.Lane, c.Run, d.Dispatch)
			if err != nil {
				t.Fatal(err)
			}
			assertRunDisposition(t, kind, got)
		})
	}
}

func assertRunDisposition(t *testing.T, kind string, got RunLogDetail) {
	t.Helper()
	if got.Response != (kind != "pending") {
		t.Fatal("durable response misclassified", kind, got)
	}
	if (got.Result != nil) != (kind == "normal") {
		t.Fatal("normalized result availability", kind, got)
	}
	if got.NoDispatch != (kind == "no_dispatch") {
		t.Fatal("no-dispatch lost", kind, got)
	}
	if (got.StreamFailure != nil) != (kind == "decode_failure") {
		t.Fatal("failure observation lost", kind, got)
	}
}
