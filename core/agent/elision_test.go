package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestElisionStubKeepsHead(t *testing.T) {
	t.Parallel()
	args := `{"path":"` + strings.Repeat("글", 90) + `"}`
	items := []codex.Item{
		{Kind: "message", Role: "user", Text: "packet"},
		{Kind: "function_call", CallID: "old-call", Name: "read_file", Arguments: args},
		{Kind: "function_call_output", CallID: "old-call", Output: strings.Repeat("output", 1000)},
	}
	got, err := elideInput(items, 500)
	if err != nil {
		t.Fatal(err)
	}
	head := string([]rune(args)[:80])
	want := fmt.Sprintf(`[elided: 6000 bytes of read_file output; %s; read_output "old-call"]`, head)
	if got[2].Output != want || !utf8.ValidString(got[2].Output) {
		t.Fatalf("stub = %q; want %q", got[2].Output, want)
	}
	if !reflect.DeepEqual(got[:2], items[:2]) || items[2].Output != strings.Repeat("output", 1000) {
		t.Fatal("elision changed a message, call, or the prior conversation")
	}
	_, err = elideInput(items, 10)
	var failure *RunError
	if !errors.As(err, &failure) || failure.Failure != "budget_exhausted" {
		t.Fatalf("unshrinkable input: %v", err)
	}
}

func TestItemsAppendOnlyUntilCompaction(t *testing.T) {
	t.Parallel()
	s, _ := testSpec(t,
		response(call("write_file", `{"path":"file","content":"first\nsecond\n"}`)),
		response(call("read_file", `{"path":"file"}`), call("list_dir", `{"path":"."}`)),
		codex.Response{Status: "incomplete", Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "partial"}, call("delete_file", `{"path":"file"}`)}},
		response(call("read_file", `{"path":"file","offset":2,"limit":1}`)),
		response(call("submit", `{"summary":"done","tests_run":[]}`)),
	)
	s.Limits.MaxInputChars = 10000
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
		if inputChars(req.Items) > s.Limits.MaxInputChars {
			t.Fatal("test exceeded the character cap")
		}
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
