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

const textFragment = "data: {\"type\":\"response.output_text.delta\",\"output_index\":0,\"content_index\":0,\"item_id\":\"msg\",\"delta\":\"hello\"}\n\n"
const toolStart = "event: response.output_item.added\ndata: {\"output_index\":1,\"item\":{\"type\":\"function_call\",\"id\":\"tool\",\"call_id\":\"call\",\"name\":\"reply\"}}\n\n"
const toolFragment = "data: {\"type\":\"response.function_call_arguments.delta\",\"output_index\":1,\"item_id\":\"tool\",\"delta\":\"{\\\"text\\\":\"}\n\n"
const streamCompleted = "event: response.completed\ndata: {\"response\":{\"usage\":{\"input_tokens\":5,\"output_tokens\":2}}}\n\n"

func TestStreamObserver(t *testing.T) {
	// The server cannot send the next frame until the previous fragment reaches
	// the observer. Buffering callbacks until terminal would deadlock this test.
	observed := make(chan struct{}, 2)
	client, _ := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		for _, frame := range []string{textFragment, toolStart + toolFragment} {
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
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	got, err := client.Complete(ctx, req)
	if err != nil || got.Status != "completed" || got.Usage != (Usage{Input: 5, Output: 2}) || len(events) != 3 {
		t.Fatalf("response %+v error %v events %+v", got, err, events)
	}
	checkProgressFragments(t, events)
	encoded, err := json.Marshal(req)
	if err != nil || strings.Contains(string(encoded), "Observer") {
		t.Fatalf("request JSON %s error %v", encoded, err)
	}
	t.Run("nil", checkNilObserver)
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
	}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("events %+v want %+v", events, want)
	}
}

func checkNilObserver(t *testing.T) {
	input := textFragment + toolStart + toolFragment + partialStream + streamCompleted
	want, err := DecodeStream(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	client, _ := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, input) })
	got, err := client.Complete(context.Background(), Request{})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("response %+v want %+v error %v", got, want, err)
	}
}

func TestStreamObserverFailure(t *testing.T) {
	for _, failOp := range []string{"begin", "append", "invalidate"} {
		t.Run(failOp, func(t *testing.T) {
			calls := 0
			client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				fmt.Fprint(w, toolStart+toolFragment+partialStream)
			})
			// Even a sink error that happens to be a provider sentinel must not
			// enter retry or account/model classification.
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

func TestStreamObserverRequestLocal(t *testing.T) {
	client, _ := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "event: response.reasoning_text.delta\ndata: {\"delta\":\"private\"}\n\n"+textFragment+streamCompleted)
	})
	for _, model := range []string{"first", "second"} {
		var got []StreamEvent
		_, err := client.Complete(context.Background(), Request{Model: model, Observer: func(event StreamEvent) error {
			got = append(got, event)
			return nil
		}})
		if err != nil || len(got) != 2 || got[1].Text != "hello" || got[1].Target.Model != model {
			t.Fatalf("events %+v error %v", got, err)
		}
	}
}
