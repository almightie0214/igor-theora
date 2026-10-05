package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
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
