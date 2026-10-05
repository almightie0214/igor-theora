package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestUsageOutput(t *testing.T) {
	dir, s := projectStore(t)
	ctx := context.Background()
	for _, spec := range []string{
		`{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"t","title":"task","spec":"spec"},{"id":"z","title":"task","spec":"spec"}]}`,
		`{"id":"h","title":"goal","spec":"spec","tasks":[{"id":"u","title":"task","spec":"spec"}]}`,
	} {
		goal, tasks, edges, err := graph.ParseGoalSpec([]byte(spec))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, run := range []struct {
		goal, task, status string
		usage              store.Usage
	}{
		{"g", "t", "succeeded", store.Usage{Input: 10, CachedInput: 6, Output: 3}},
		{"g", "z", "failed", store.Usage{Input: 20, CachedInput: 8, Output: 4}},
		{"g", "z", "running", store.Usage{}},
		{"h", "u", "succeeded", store.Usage{Input: 5, CachedInput: 2, Output: 1}},
	} {
		id, err := s.StartRun(ctx, store.Run{GoalID: run.goal, TaskID: run.task, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		if run.status != "running" {
			var failure graph.Failure
			if run.status == "failed" {
				failure = graph.BudgetExhausted
			}
			if err := s.FinishRun(ctx, id, run.status, failure, `{}`, run.usage, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"goals", nil, []string{"ID RUNS FAILED INPUT CACHED OUTPUT", "g 3 1 30 14 7", "h 1 0 5 2 1", "TOTAL 4 1 35 16 8"}},
		{"tasks", []string{"g"}, []string{"ID RUNS FAILED INPUT CACHED OUTPUT", "t 1 0 10 6 3", "z 2 1 20 8 4", "TOTAL 3 1 30 14 7"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := usageOutput(ctx, s, tc.args, &out); err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
			if len(lines) != len(tc.want) || strings.Contains(out.String(), "\t") {
				t.Fatalf("invalid table: %q", out.String())
			}
			for i, want := range tc.want {
				if got := strings.Join(strings.Fields(lines[i]), " "); got != want {
					t.Errorf("row %d: %q; want %q", i, got, want)
				}
			}
			code, text, stderr := invoke(t, t.TempDir(), append([]string{"usage", "--project", dir}, tc.args...)...)
			if code != 0 || text != out.String() || stderr != "" {
				t.Fatalf("usage command: %d %q %s", code, text, stderr)
			}
		})
	}
}

func TestUsageOutputErrors(t *testing.T) {
	dir, s := projectStore(t)
	seedTask(t, s)
	seedRun(t, s, "implement", 1)
	ctx := context.Background()
	var out bytes.Buffer
	if err := usageOutput(ctx, s, []string{"missing"}, &out); err == nil || err.Error() != `goal "missing" not found` || out.Len() != 0 {
		t.Fatalf("missing goal: %v %q", err, out.String())
	}
	code, text, stderr := invoke(t, dir, "usage", "missing")
	if code != 1 || text != "" || !strings.Contains(stderr, "not found") {
		t.Fatalf("missing goal command: %d %q %s", code, text, stderr)
	}
	reader, writer := io.Pipe()
	reader.Close()
	defer writer.Close()
	if err := usageOutput(ctx, s, nil, writer); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("write error: %v", err)
	}
}

func TestUsageOutputEmpty(t *testing.T) {
	_, s := projectStore(t)
	var out bytes.Buffer
	if err := usageOutput(context.Background(), s, nil, &out); err != nil {
		t.Fatal(err)
	}
	want := "ID     RUNS  FAILED  INPUT  CACHED  OUTPUT\nTOTAL  0     0       0      0       0\n"
	if out.String() != want {
		t.Fatalf("empty usage: %q; want %q", out.String(), want)
	}
}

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
