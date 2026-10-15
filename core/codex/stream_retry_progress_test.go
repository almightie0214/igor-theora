package codex

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"
)

func TestStreamAttemptChanges(t *testing.T) {
	for _, outcome := range []string{"broken", "overloaded", "incomplete", "rejected", "cancel", "http"} {
		t.Run(outcome, func(t *testing.T) { checkAttemptOutcome(t, outcome) })
	}
}

func checkAttemptOutcome(t *testing.T, outcome string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls > 1 {
			fmt.Fprint(w, textFragment+streamCompleted)
			return
		}
		if outcome == "http" {
			w.WriteHeader(503)
			return
		}
		fmt.Fprint(w, textFragment)
		switch outcome {
		case "overloaded":
			fmt.Fprint(w, "event: response.failed\ndata: {\"response\":{\"error\":{\"code\":\"server_is_overloaded\"}}}\n\n")
		case "incomplete":
			fmt.Fprint(w, "event: response.incomplete\ndata: {}\n\n")
		case "rejected":
			fmt.Fprint(w, "event: response.failed\ndata: {\"response\":{\"error\":{\"code\":\"invalid_model\"}}}\n\n")
		case "cancel":
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}
	})
	var ops []string
	client.opts.Wait = func(context.Context, time.Duration) error {
		*waits = append(*waits, 2*time.Second)
		if len(ops) == 0 || ops[len(ops)-1] != "invalidate" {
			t.Error("retry started before invalidation", ops)
		}
		return nil
	}
	got, err := client.Complete(ctx, Request{Observer: func(event StreamEvent) error {
		ops = append(ops, event.Op)
		if outcome == "cancel" && event.Op == "append" {
			cancel()
		}
		return nil
	}})
	want := []string{"begin", "append", "invalidate"}
	wantCalls := 1
	switch outcome {
	case "broken", "overloaded":
		want = append(want, "begin", "append")
		wantCalls = 2
	case "http":
		want = []string{"begin", "invalidate", "begin", "append"}
		wantCalls = 2
	}
	if !reflect.DeepEqual(ops, want) || calls != wantCalls || len(*waits) != wantCalls-1 {
		t.Fatalf("ops %v want %v calls %d waits %v", ops, want, calls, *waits)
	}
	if outcome == "cancel" {
		if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(got, Response{}) {
			t.Fatalf("response %+v error %v", got, err)
		}
	} else if err != nil || got.Status == "" {
		t.Fatalf("response %+v error %v", got, err)
	}
}

func TestStreamAttemptAuthRefresh(t *testing.T) {
	calls := 0
	client, _ := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusUnauthorized)
	})
	// A no-refresh account ends after the HTTP rejection, with no extra begin.
	client.opts.NoRefresh = true
	var ops []string
	_, err := client.Complete(context.Background(), Request{Observer: func(event StreamEvent) error {
		ops = append(ops, event.Op)
		return nil
	}})
	if calls != 1 || !errors.Is(err, ErrTokenExpired) || !reflect.DeepEqual(ops, []string{"begin", "invalidate"}) {
		t.Fatalf("ops %v calls %d error %v", ops, calls, err)
	}
}
