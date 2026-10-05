package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestStatusAndLogOutputs(t *testing.T) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	id := seedRun(t, s, "implement", 1)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := s.AppendEvent(context.Background(), id, "note", `{"message":"hello"}`, at); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := invoke(t, dir, "status")
	want := "ID   STATUS   ATTEMPT  STAGE      BLOCKED_REASON  MERGED_COMMIT\ng    open     -        -          -               -\ng/t  running  1        implement  -               -\n"
	if code != 0 || out != want || stderr != "" {
		t.Fatalf("status: %d %q %s; want %q", code, out, stderr, want)
	}
	code, out, stderr = invoke(t, dir, "log", "g/t")
	want = "run 1 g/t/a1/implement-r1 [running]\n2026-01-02T03:04:05Z note {\"message\":\"hello\"}\n"
	if code != 0 || out != want || stderr != "" {
		t.Fatalf("log: %d %q %s", code, out, stderr)
	}
	code, out, stderr = invoke(t, dir, "log", "g/t", "--attempt", "1", "--run", "1", "--raw")
	want = "run 1 g/t/a1/implement-r1 [running]\n{\"message\":\"hello\"}\n"
	if code != 0 || out != want || stderr != "" {
		t.Fatalf("raw: %d %q %s", code, out, stderr)
	}
}

func TestLogInterleavesMergeAndGateEvents(t *testing.T) {
	dir, s := projectStore(t)
	seedTask(t, s)
	mergeID := seedRun(t, s, "merge", 0)
	gateID := seedRun(t, s, "gate", 1)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, event := range []store.Event{
		{RunID: gateID, At: at.Add(time.Second), Kind: "tool_result", Payload: `{"gate":"passed"}`},
		{RunID: mergeID, At: at, Kind: "note", Payload: `{ "phase": "start" }`},
		{RunID: mergeID, At: at.Add(time.Second), Kind: "note", Payload: `{"phase":"complete"}`},
	} {
		if err := s.AppendEvent(context.Background(), event.RunID, event.Kind, event.Payload, event.At); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"chronological", nil, "run 1 g/t/a1/merge [running]\n2026-01-02T03:04:05Z note { \"phase\": \"start\" }\nrun 2 g/t/a1/gate-r1 [running]\n2026-01-02T03:04:06Z tool_result {\"gate\":\"passed\"}\nrun 1 g/t/a1/merge [running]\n2026-01-02T03:04:06Z note {\"phase\":\"complete\"}\n"},
		{"raw", []string{"--raw"}, "run 1 g/t/a1/merge [running]\n{ \"phase\": \"start\" }\nrun 2 g/t/a1/gate-r1 [running]\n{\"gate\":\"passed\"}\nrun 1 g/t/a1/merge [running]\n{\"phase\":\"complete\"}\n"},
		{"selected", []string{"--run", "1", "--attempt", "1"}, "run 1 g/t/a1/merge [running]\n2026-01-02T03:04:05Z note { \"phase\": \"start\" }\n2026-01-02T03:04:06Z note {\"phase\":\"complete\"}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, stderr := invoke(t, dir, append([]string{"log", "g/t"}, tc.args...)...)
			if code != 0 || out != tc.want || stderr != "" {
				t.Fatalf("log: %d %q %s; want %q", code, out, stderr, tc.want)
			}
		})
	}
}

func TestLogShowsRunWithoutEvents(t *testing.T) {
	dir, s := projectStore(t)
	seedTask(t, s)
	seedRun(t, s, "prepare", 0)
	code, out, stderr := invoke(t, dir, "log", "g/t")
	if code != 0 || out != "run 1 g/t/a1/prepare [running]\n" || stderr != "" {
		t.Fatalf("eventless run: %d %q %s", code, out, stderr)
	}
}

func TestOutputFiltersRejectMissingSelections(t *testing.T) {
	dir, s := projectStore(t)
	seedTask(t, s)
	seedRun(t, s, "implement", 1)
	code, out, _ := invoke(t, dir, "log", "g/t", "--attempt", "2")
	if code != 0 || out != "" {
		t.Fatalf("attempt filter: %d %q", code, out)
	}
	code, _, stderr := invoke(t, dir, "log", "g/t", "--run", "2")
	if code != 1 || !strings.Contains(stderr, "not found") {
		t.Fatalf("run filter: %d %s", code, stderr)
	}
	code, _, _ = invoke(t, dir, "status", "missing")
	if code != 1 {
		t.Fatal("missing goal accepted")
	}
}
