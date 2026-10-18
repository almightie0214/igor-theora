package agent

import (
	"bytes"

	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"

	"testing"
)

func assertRequestRecords(t *testing.T, events []EventRecord, sent []codex.Request) []map[string]json.RawMessage {
	requests, err := AssembleRequests(events)
	if err != nil || len(requests) != len(sent) {
		t.Fatalf("assembled=%d sent=%d error=%v", len(requests), len(sent), err)
	}
	var payloads []map[string]json.RawMessage
	for _, event := range events {
		if event.Kind != ModelRequest {
			continue
		}
		i := len(payloads)
		actual, err := json.Marshal(sent[i])
		if err != nil {
			t.Fatal(err)
		}
		got, err := json.Marshal(requests[i])
		if err != nil || !bytes.Equal(actual, got) {
			t.Fatalf("request %d round trip differs: error=%v", i, err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(event.Payload), &fields); err != nil {
			t.Fatal(err)
		}
		if fields["Items"] != nil || fields["Keep"] == nil || fields["Append"] == nil {
			t.Fatalf("request %d not reference format: %s", i, event.Payload)
		}
		for _, key := range []string{"Instructions", "Tools"} {
			changed := i == 0
			if i > 0 {
				old, _, _ := requestFields(sent[i-1])
				next, _, _ := requestFields(sent[i])
				changed = !bytes.Equal(old[key], next[key])
			}
			if (fields[key] != nil) != changed {
				t.Fatalf("request %d header %s change=%t, payload=%s", i, key, changed, event.Payload)
			}
		}
		payloads = append(payloads, fields)
	}
	return payloads
}

func captureRequestEvents(s *Spec) *[]EventRecord {
	events := new([]EventRecord)
	s.Sink = func(kind string, data json.RawMessage) error {
		*events = append(*events, EventRecord{Kind: kind, Payload: string(data)})
		return nil
	}
	return events
}
