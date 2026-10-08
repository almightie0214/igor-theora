package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestEventsCompactConvertsAndVerifies(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	first := seedCompactRun(t, s, 1)
	bad := seedCompactRun(t, s, 2)
	last := seedCompactRun(t, s, 3)
	// This valid JSON loses a message part boundary during typed assembly.
	// Verification must reject the whole run, not store that changed request.
	appendCompactEvent(t, s, bad, "model_request", `{"Items":[{"type":"message","role":"user","content":[{"type":"input_text","text":"a"},{"type":"input_text","text":"b"}]}]}`)
	before := compactRunEvents(t, s, first, bad, last)
	code, out, stderr := invoke(t, t.TempDir(), "events", "compact", "--project", dir)
	if code != 1 || !strings.Contains(stderr, fmt.Sprintf("run %d: request", bad)) || !strings.Contains(stderr, "differs from original snapshot") {
		t.Fatalf("compact mismatch: %d %q %s", code, out, stderr)
	}
	assertCompactCounts(t, out, 2, 0, 1)
	after := compactRunEvents(t, s, first, bad, last)
	for _, id := range []int64{first, last} {
		assertCompactRun(t, before[id], after[id])
	}
	if !reflect.DeepEqual(before[bad], after[bad]) {
		t.Fatal("mismatching run was partially changed")
	}
	code, out, stderr = invoke(t, dir, "events", "compact")
	if code != 1 || !strings.Contains(stderr, fmt.Sprintf("run %d:", bad)) {
		t.Fatalf("second compact: %d %q %s", code, out, stderr)
	}
	assertCompactCounts(t, out, 0, 2, 1)
	if again := compactRunEvents(t, s, first, bad, last); !reflect.DeepEqual(after, again) {
		t.Fatal("second compact changed events")
	}
	t.Run("lock refuses without changing database", func(t *testing.T) {
		assertCompactLock(t, dir)
	})
}

func seedCompactRun(t *testing.T, s *store.Store, round int) int64 {
	id := seedRun(t, s, "implement", round)
	packet := codex.Item{Kind: "message", Role: "user", Text: strings.Repeat("packet", 1000)}
	call := codex.Item{Kind: "function_call", CallID: "call", Name: "run", Arguments: `{"argv":["go","test"]}`}
	output := codex.Item{Kind: "function_call_output", CallID: "call", Output: strings.Repeat("output", 2000)}
	req := codex.Request{Model: "model", Instructions: strings.Repeat("contract", 1000), RunID: fmt.Sprint(id), Items: []codex.Item{packet}, Tools: []codex.ToolSpec{{Name: "run", Parameters: json.RawMessage(`{"type":"object"}`)}}}
	appendCompactJSON(t, s, id, "model_request", req)
	appendCompactJSON(t, s, id, "model_response", codex.Response{Items: []codex.Item{call}})
	appendCompactJSON(t, s, id, "tool_call", call)
	appendCompactJSON(t, s, id, "tool_result", output)
	appendCompactEvent(t, s, id, "note", `{"text":"unchanged"}`)
	req.Items = append(req.Items, call, output)
	appendCompactJSON(t, s, id, "model_request", req)
	appendCompactJSON(t, s, id, "model_request", req)
	return id
}

func appendCompactJSON(t *testing.T, s *store.Store, id int64, kind string, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	appendCompactEvent(t, s, id, kind, string(data))
}

func appendCompactEvent(t *testing.T, s *store.Store, id int64, kind, payload string) {
	at := time.Date(2026, 10, 7, 1, 0, 0, 0, time.UTC)
	if err := s.AppendEvent(context.Background(), id, kind, payload, at); err != nil {
		t.Fatal(err)
	}
}

func compactRunEvents(t *testing.T, s *store.Store, ids ...int64) map[int64][]store.Event {
	events := make(map[int64][]store.Event)
	for _, id := range ids {
		var err error
		events[id], err = s.Events(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
	}
	return events
}

func assertCompactCounts(t *testing.T, out string, changed, skipped, failed int) {
	var c, s, f int
	var before, after int64
	n, err := fmt.Sscanf(out, "changed runs: %d, skipped runs: %d, failed runs: %d, file bytes: %d -> %d", &c, &s, &f, &before, &after)
	if err != nil || n != 5 || c != changed || s != skipped || f != failed || before <= 0 || after <= 0 {
		t.Fatalf("compact summary: %q, scan error=%v", out, err)
	}
}

func assertCompactRun(t *testing.T, before, after []store.Event) {
	original, err := engine.RunRequests(before)
	if err != nil {
		t.Fatal(err)
	}
	converted, err := engine.RunRequests(after)
	if err != nil || !reflect.DeepEqual(original, converted) || len(before) != len(after) {
		t.Fatalf("requests differ: error=%v", err)
	}
	var oldBytes, newBytes int
	for i, event := range after {
		old := before[i]
		if event.Kind == "model_request" {
			oldBytes += len(old.Payload)
			newBytes += len(event.Payload)
			var fields map[string]json.RawMessage
			if err := json.Unmarshal([]byte(event.Payload), &fields); err != nil || fields["Items"] != nil || fields["Keep"] == nil || fields["Append"] == nil {
				t.Fatalf("not reference format: %s (%v)", event.Payload, err)
			}
			old.Payload = event.Payload
		}
		if !reflect.DeepEqual(old, event) {
			t.Fatalf("event metadata or non-request payload changed at %d", i)
		}
	}
	if newBytes >= oldBytes {
		t.Fatalf("request payload bytes %d -> %d did not shrink", oldBytes, newBytes)
	}
}

func assertCompactLock(t *testing.T, dir string) {
	data := filepath.Join(dir, ".theora", "data")
	writeTestFile(t, filepath.Join(data, "run.lock"), "not even a pid")
	files, err := os.ReadDir(data)
	if err != nil {
		t.Fatal(err)
	}
	before := make(map[string][]byte)
	for _, file := range files {
		if strings.HasPrefix(file.Name(), "core.sqlite3") {
			before[file.Name()], err = os.ReadFile(filepath.Join(data, file.Name()))
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	code, out, stderr := invoke(t, dir, "events", "compact")
	if code != 1 || out != "" || !strings.Contains(stderr, "theora run이 실행 중이다") {
		t.Fatalf("lock: %d %q %s", code, out, stderr)
	}
	for name, want := range before {
		got, err := os.ReadFile(filepath.Join(data, name))
		if err != nil || !bytes.Equal(want, got) {
			t.Fatalf("lock refusal changed %s: %v", name, err)
		}
	}
	if err := os.Remove(filepath.Join(data, "run.lock")); err != nil {
		t.Fatal(err)
	}
}

func TestEventsCompactSuccessAndArguments(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	seedCompactRun(t, s, 1)
	seedRun(t, s, "gate", 1)
	for i := range 2 {
		code, out, stderr := invoke(t, dir, "events", "compact")
		if code != 0 || stderr != "" {
			t.Fatalf("compact %d: %d %q %s", i, code, out, stderr)
		}
		assertCompactCounts(t, out, 1-i, 1+i, 0)
	}
	for _, args := range [][]string{{"events"}, {"events", "unknown"}, {"events", "compact", "extra"}, {"events", "compact", "--raw"}} {
		if code, _, _ := invoke(t, dir, args...); code != 2 {
			t.Fatalf("arguments %v: code %d", args, code)
		}
	}
	empty := t.TempDir()
	if code, _, stderr := invoke(t, empty, "events", "compact"); code != 1 || !strings.Contains(stderr, "find events database") {
		t.Fatalf("missing DB: %d %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(empty, ".theora")); !os.IsNotExist(err) {
		t.Fatalf("compact created a missing DB directory: %v", err)
	}
}
