package agent

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestItemsAppendOnlyUntilCompaction(t *testing.T) {
	t.Parallel()
	s, _ := testSpec(t,
		response(call("write_file", `{"path":"file","content":"first\nsecond\n"}`)),
		response(call("read_file", `{"path":"file"}`), call("list_dir", `{"path":"."}`)),
		codex.Response{Status: "incomplete", Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "partial"}, call("delete_file", `{"path":"file"}`)}},
		response(call("read_file", `{"path":"file","offset":2,"limit":1}`)),
		response(call("submit", `{"summary":"done","tests_run":[]}`)),
	)
	var events []EventRecord
	s.Sink = func(kind string, payload json.RawMessage) error {
		events = append(events, EventRecord{Kind: kind, Payload: string(payload)})
		return nil
	}
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	requests, err := AssembleRequests(events)
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 5 {
		t.Fatalf("requests = %d; want 5", len(requests))
	}
	for i, req := range requests {
		if i == 0 {
			continue
		}
		prior := requests[i-1].Items
		if len(req.Items) <= len(prior) || !reflect.DeepEqual(prior, req.Items[:len(prior)]) {
			t.Fatalf("request %d is not an extension of request %d", i, i-1)
		}
		if req.Instructions != requests[0].Instructions || !reflect.DeepEqual(req.Tools, requests[0].Tools) {
			t.Fatal("instructions or tools changed within the run")
		}
	}
}
