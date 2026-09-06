package studio

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
)

func TestAgentLoopSettlementFailureReplay(t *testing.T) {
	for _, text := range []string{reviewTerminal, `{"kind":"tool","tool":{"name":"workspace.write","path":"result.txt","content":"hello"}}`, `invalid terminal JSON`} {
		t.Run(text, func(t *testing.T) {
			s, c, port := loopFixture(t)
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				replyLoop(w, text)
			}))
			defer server.Close()
			failure := errors.New("settlement unavailable")
			executor := loopHTTP(s, server.URL)
			executor.port.Settle = func(context.Context, ReservationResult, DispatchEvidence) error { return failure }
			result, err := NewAgentExecutor(s, executor, port).Execute(context.Background(), c)
			if !errors.Is(err, failure) {
				t.Fatalf("missing settlement failure: %v", err)
			}
			if result.Outcome == "completed" || result.Output != nil || len(result.Calls) != 0 {
				t.Errorf("false completion or Tool execution: %+v", result)
			}
			reopened, err := OpenStore(context.Background(), s.db)
			if err != nil {
				t.Fatal(err)
			}
			replay, err := NewAgentExecutor(reopened, loopHTTP(reopened, server.URL), port).Execute(context.Background(), c)
			if err != nil || !reflect.DeepEqual(replay, result) || calls.Load() != 1 {
				t.Fatalf("replay %+v %v calls=%d", replay, err, calls.Load())
			}
			if replay.Outcome == "completed" {
				t.Fatal("settlement failure replayed as Agent completion")
			}
		})
	}
}
