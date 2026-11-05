package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestStreamObserver(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"StreamObserver", checkStreamObserver},
		{"StreamAttemptChanges", checkStreamAttemptChanges},
		{"StreamObserverFailure", checkStreamObserverFailure},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func authTestContext(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	if deadline, ok := t.Deadline(); ok {
		deadline = deadline.Add(-time.Until(deadline) / 10)
		return context.WithDeadline(context.Background(), deadline)
	}
	return context.WithCancel(context.Background())
}

func awaitSignal[T any](t *testing.T, ctx context.Context, ch <-chan T, what string) T {
	t.Helper()
	var timeout <-chan time.Time
	if deadline, ok := ctx.Deadline(); ok {
		timer := time.NewTimer(time.Until(deadline))
		defer timer.Stop()
		timeout = timer.C
	}
	select {
	case value := <-ch:
		return value
	case <-timeout:
		t.Fatalf("timeout waiting for %s", what)
		var zero T
		return zero
	}
}

func awaitAuthStep(t *testing.T, ctx context.Context, ready <-chan struct{}, result <-chan error) {
	t.Helper()
	select {
	case <-ready:
	case err := <-result:
		t.Fatalf("operation ended before reaching the expected boundary: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func checkStreamObserver(t *testing.T) {
	// Buffering callbacks until terminal would deadlock: the server waits for each fragment to reach the observer.
	observed := make(chan struct{}, 2)
	client, _ := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		for _, frame := range []string{textFragment, toolStart + toolFragment, summaryFragment} {
			fmt.Fprint(w, frame)
			w.(http.Flusher).Flush()
			select {
			case <-observed:
			case <-r.Context().Done():
				return
			}
		}
		fmt.Fprint(w, streamCompleted)
	})
	var events []StreamEvent
	req := Request{Model: "m", Observer: func(event StreamEvent) error {
		events = append(events, event)
		if event.Op == "append" {
			observed <- struct{}{}
		}
		return nil
	}}
	ctx, cancel := authTestContext(t)
	defer cancel()
	got, err := client.Complete(ctx, req)
	if err != nil || got.Status != "completed" || !reflect.DeepEqual(got.Usage, Usage{Input: 5, Output: 2, Known: UsageKnown{Input: true, Output: true}}) || len(events) != 4 {
		t.Fatalf("response %+v error %v events %+v", got, err, events)
	}
	checkProgressFragments(t, events)
	encoded, err := json.Marshal(req)
	if err != nil || strings.Contains(string(encoded), "Observer") {
		t.Fatalf("request JSON %s error %v", encoded, err)
	}
	t.Run("nil", checkNilObserver)
}

func checkStreamAttemptChanges(t *testing.T) {
	for _, outcome := range []string{"broken", "overloaded", "incomplete", "rejected", "cancel", "http"} {
		t.Run(outcome, func(t *testing.T) { checkAttemptOutcome(t, outcome) })
	}
}

func checkStreamObserverFailure(t *testing.T) {
	for _, failOp := range []string{"begin", "append", "invalidate"} {
		t.Run(failOp, func(t *testing.T) {
			calls := 0
			client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				fmt.Fprint(w, toolStart+toolFragment+partialStream)
			})
			// A provider sentinel from the sink must not enter retry or account/model classification.
			cause := ErrStreamBroken
			got, err := client.Complete(context.Background(), Request{Observer: func(event StreamEvent) error {
				if event.Op == failOp {
					return cause
				}
				return nil
			}})
			var delivery *ErrStreamObserver
			wantCalls := 1
			if failOp == "begin" {
				wantCalls = 0
			}
			if !errors.As(err, &delivery) || delivery.Cause != cause || errors.Is(err, ErrProviderUnavailable) || calls != wantCalls || len(*waits) != 0 || !reflect.DeepEqual(got, Response{}) {
				t.Fatalf("response %+v error %v calls %d waits %v", got, err, calls, *waits)
			}
		})
	}
}

const toolFragment = "data: {\"type\":\"response.function_call_arguments.delta\",\"output_index\":1,\"item_id\":\"tool\",\"delta\":\"{\\\"text\\\":\"}\n\n"

const toolStart = "event: response.output_item.added\ndata: {\"output_index\":1,\"item\":{\"type\":\"function_call\",\"id\":\"tool\",\"call_id\":\"call\",\"name\":\"reply\"}}\n\n"

const textFragment = "data: {\"type\":\"response.output_text.delta\",\"output_index\":0,\"content_index\":0,\"item_id\":\"msg\",\"delta\":\"hello\"}\n\n"

const summaryFragment = "data: {\"type\":\"response.reasoning_summary_text.delta\",\"output_index\":2,\"summary_index\":3,\"item_id\":\"thought\",\"delta\":\"summary\"}\n\n" +
	"event: response.output_item.added\ndata: {\"output_index\":2,\"item\":{\"type\":\"reasoning\",\"id\":\"thought\",\"encrypted_content\":\"private\"}}\n\n" +
	"event: response.reasoning_summary_text.done\ndata: {\"text\":\"not a delta\"}\n\n"

const streamCompleted = "event: response.completed\ndata: {\"response\":{\"usage\":{\"input_tokens\":5,\"output_tokens\":2}}}\n\n"

func checkNilObserver(t *testing.T) {
	input := textFragment + toolStart + toolFragment + partialStream + streamCompleted
	want, err := decodeProgress(strings.NewReader(input), nil)
	if err != nil {
		t.Fatal(err)
	}
	client, _ := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, input) })
	got, err := client.Complete(context.Background(), Request{})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("response %+v want %+v error %v", got, want, err)
	}
}

func checkProgressFragments(t *testing.T, events []StreamEvent) {
	if events[0].Op != "begin" || events[0].Target.Model != "m" || events[0].Target.Provider != "codex" {
		t.Fatal(events)
	}
	target := events[0].Target
	want := []StreamEvent{
		{Op: "begin", Target: target},
		{Op: "append", Kind: "text", Text: "hello", ItemID: "msg", Target: target},
		{Op: "append", Kind: "arguments", Text: `{"text":`, Item: 1, ItemID: "tool", Name: "reply", CallID: "call", Target: target},
		{Op: "append", Kind: "summary", Text: "summary", Item: 2, Part: 3, ItemID: "thought", Target: target},
	}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("events %+v want %+v", events, want)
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
