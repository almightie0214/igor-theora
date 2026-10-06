package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/almightie0214/igor-theora/core/codex"
)

// CompactRequests builds and verifies all request payloads in an old-format run.
// A nil result means the run has no snapshots to convert. Events are not changed.
func CompactRequests(events []EventRecord) ([]json.RawMessage, error) {
	old, err := hasRequestSnapshots(events)
	if err != nil || !old {
		return nil, err
	}
	original, err := AssembleRequests(events)
	if err != nil {
		return nil, err
	}
	converted := append([]EventRecord(nil), events...)
	var log requestLog
	var payloads []json.RawMessage
	for i, event := range events {
		if event.Kind == ModelRequest {
			req := original[len(payloads)]
			data, err := BuildRequestRefs(log.previous, log.responses, log.outputs, req)
			if err != nil {
				return nil, fmt.Errorf("build request %d: %w", len(payloads)+1, err)
			}
			converted[i].Payload = string(data)
			payloads = append(payloads, data)
			log.previous = &req
		}
		if err := log.record(event.Kind, json.RawMessage(converted[i].Payload)); err != nil {
			return nil, err
		}
	}
	if err := verifyCompactRequests(events, converted, original); err != nil {
		return nil, err
	}
	return payloads, nil
}

func hasRequestSnapshots(events []EventRecord) (bool, error) {
	old := false
	for _, event := range events {
		if event.Kind != ModelRequest {
			continue
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(event.Payload), &fields); err != nil {
			return false, fmt.Errorf("read request format: %w", err)
		}
		_, snapshot := fields["Items"]
		old = old || snapshot
	}
	return old, nil
}

func verifyCompactRequests(events, converted []EventRecord, original []codex.Request) error {
	requests, err := AssembleRequests(converted)
	if err != nil {
		return fmt.Errorf("assemble converted requests: %w", err)
	}
	index := 0
	for _, event := range events {
		if event.Kind != ModelRequest {
			continue
		}
		want, err := json.Marshal(original[index])
		if err != nil {
			return err
		}
		got, err := json.Marshal(requests[index])
		if err != nil {
			return err
		}
		if !bytes.Equal(want, got) {
			return fmt.Errorf("request %d: assembled request differs from original", index+1)
		}
		// Typed parsing must not silently discard snapshot content (for example,
		// multiple message parts or fields unknown to the current request type).
		if err := verifySnapshotJSON(event.Payload, got); err != nil {
			return fmt.Errorf("request %d: %w", index+1, err)
		}
		index++
	}
	return nil
}

func verifySnapshotJSON(payload string, assembled []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(payload), &fields); err != nil {
		return err
	}
	if fields["Items"] == nil {
		return nil
	}
	var actual map[string]json.RawMessage
	if err := json.Unmarshal(assembled, &actual); err != nil {
		return err
	}
	for key, raw := range fields {
		var want, got any
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&want); err != nil {
			return err
		}
		decoder = json.NewDecoder(bytes.NewReader(actual[key]))
		decoder.UseNumber()
		if err := decoder.Decode(&got); err != nil {
			return fmt.Errorf("assembled request lacks original field %s", key)
		}
		if !reflect.DeepEqual(want, got) {
			return fmt.Errorf("assembled %s differs from original snapshot", key)
		}
	}
	return nil
}

// RequestEvents expands reference payloads for display, retaining snapshot JSON.
func RequestEvents(events []EventRecord) ([]EventRecord, error) {
	requests, err := AssembleRequests(events)
	if err != nil {
		return nil, err
	}
	events = append([]EventRecord(nil), events...)
	index := 0
	for i, event := range events {
		if event.Kind != ModelRequest {
			continue
		}
		var snapshot struct{ Items json.RawMessage }
		json.Unmarshal([]byte(event.Payload), &snapshot)
		if snapshot.Items == nil {
			payload, err := json.Marshal(requests[index])
			if err != nil {
				return nil, err
			}
			events[i].Payload = string(payload)
		}
		index++
	}
	return events, nil
}
