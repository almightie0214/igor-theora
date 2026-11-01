package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"

	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func caseRetroAttemptsCommand(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	ctx := context.Background()
	code, out, stderr := invoke(t, dir, "retro", "attempts")
	if code != 0 || out != "해당 기간 attempt 없음\n" {
		t.Fatalf("empty: %d %q %s", code, out, stderr)
	}
	code, out, stderr = invoke(t, dir, "retro", "attempts", "--json")
	if code != 0 || strings.TrimSpace(out) != "[]" {
		t.Fatalf("empty JSON: %d %q %s", code, out, stderr)
	}
	at := seedRetroAttempt(t, s)
	want, err := s.AttemptLedger(ctx, at.Add(-time.Hour), at.Add(time.Hour))
	if err != nil || len(want) != 1 {
		t.Fatalf("ledger: %+v %v", want, err)
	}
	for _, args := range [][]string{{"retro", "attempts", "--json"}, {"retro", "attempts", "--since", "36h", "--json"}, {"retro", "attempts", "--json", "--since=7d", "--project", dir}} {
		code, out, stderr := invoke(t, dir, args...)
		var got []store.AttemptRow
		if code != 0 {
			t.Fatalf("JSON: %d %s", code, stderr)
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("JSON round trip: got %+v want %+v", got, want)
		}
	}
	code, out, stderr = invoke(t, dir, "retro", "attempts")
	if code != 0 {
		t.Fatalf("table: %d %s", code, stderr)
	}
	for _, text := range []string{"NO", "attempt", "models", "rounds", "outcome", "findings", "rejected", "impl(unc/cached/out)", "review(unc/cached/out)", "impl_min", "review_min", "gate_min", "wall_min", "spec", "touches", "allowed", "deps", fmt.Sprintf("G-%d/T-%d", want[0].GoalSeq, want[0].TaskSeq), "codex/A,codex/B", "120/80/20", "merged"} {
		if !strings.Contains(out, text) {
			t.Errorf("table missing %q: %s", text, out)
		}
	}
	t.Run("argument validation before configuration", checkRetroAttemptsArguments)
	t.Run("grade table", checkRetroGradeTable)
}

func checkRetroGradeTable(t *testing.T) {
	changedLines := 29
	row := store.AttemptRow{Source: "sample/work", Arm: "a", Models: []string{"codex/A"}, Outcome: "passed", GradeBlocking: 2,
		Grade: store.Usage{Input: 73, CachedInput: 31, Output: 17}, Lanes: 3, CauseFixed: 5, CauseUnresolved: 1}
	for _, test := range []struct {
		name    string
		verdict string
		lines   *int
		want    []string
	}{
		{"graded zero lines", "changes_requested", new(int), []string{"changes_requested", "2", "0", "42/31/17", "3", "5", "1"}},
		{"graded lines", "changes_requested", &changedLines, []string{"changes_requested", "2", "29", "42/31/17", "3", "5", "1"}},
		{"ungraded", "", nil, []string{"–", "–", "–", "42/31/17", "3", "5", "1"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			row.GradeVerdict, row.GradeLines = test.verdict, test.lines
			var out strings.Builder
			if err := retroAttemptsOutput(&out, []store.AttemptRow{row}, false, goalNumberSet{}); err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(out.String()), "\n")
			header, values := strings.Fields(lines[0]), strings.Fields(lines[1])
			if len(header) != len(values) {
				t.Fatalf("column count: %s", out.String())
			}
			for i, name := range []string{"grade", "grade_blocking", "grade_lines", "grade(unc/cached/out)", "lanes", "cause_fixed", "cause_unresolved"} {
				column := slices.Index(header, name)
				if column < 0 || values[column] != test.want[i] {
					t.Errorf("%s: want %q: %s", name, test.want[i], out.String())
				}
			}
		})
	}
}

func caseRetroMetricsCommand(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	ctx := context.Background()
	path := settingsFileIn("theora.json")
	cfg, err := config.ParseWith(path, []byte("{}"), []byte(readFileString(t, path)))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Limits.SharedPaths = []string{"shared/"}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, string(data))
	if err := s.AddGoal(ctx, graph.Goal{ID: "g", Title: "goal", Spec: "spec"}, []graph.Task{
		{GoalID: "g", ID: "wait", Title: "wait", Spec: "spec", Status: graph.ReadyStatus, Touches: []string{"shared/a"}},
		{GoalID: "g", ID: "busy", Title: "busy", Spec: "spec", Status: graph.ReadyStatus, Touches: []string{"shared/a"}},
	}, nil); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	for _, r := range []store.Run{
		{GoalID: "g", TaskID: "wait", Stage: "prepare", Attempt: 1, Round: 1, StartedAt: now},
		{GoalID: "g", TaskID: "busy", Stage: "implement", Attempt: 1, Round: 1, StartedAt: now.Add(-time.Minute)},
	} {
		if _, err := s.StartRun(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"retro", "metrics", "--json"}, {"retro", "metrics", "--since", "36h", "--json"}, {"retro", "metrics", "--json", "--since=7d"}} {
		checkRetroJSON(t, s, cfg, dir, args)
	}
	code, out, stderr := invoke(t, dir, "retro", "metrics")
	if code != 0 {
		t.Fatalf("table: %d %s", code, stderr)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if !strings.Contains(lines[0], "run목록") {
		t.Fatalf("table header: %s", out)
	}
	var names []string
	for _, line := range lines[1:] {
		names = append(names, strings.Fields(line)[0])
	}
	if !slices.IsSorted(names) || len(names) == 0 {
		t.Fatalf("not sorted: %v", names)
	}
}

func checkRetroAttemptsArguments(t *testing.T) {
	testHome(t)
	dir := t.TempDir()
	for _, value := range []string{"bad", "0d", "-1h", "999999999999999999999d", "7dextra", "", "1h2d"} {
		code, _, stderr := invoke(t, dir, "retro", "attempts", "--since="+value, "--json")
		if code != 2 || !strings.Contains(stderr, "arguments") || !strings.Contains(stderr, "--since") {
			t.Errorf("--since=%q: %d %s", value, code, stderr)
		}
	}
	for _, args := range [][]string{{"retro", "attempts", "--all"}, {"retro", "attempts", "extra"}} {
		code, _, stderr := invoke(t, dir, args...)
		if code != 2 || !strings.Contains(stderr, "arguments") {
			t.Errorf("accepted %v: %d %s", args, code, stderr)
		}
	}
}

func checkRetroJSON(t *testing.T, s *store.Store, cfg config.Config, dir string, args []string) {
	code, out, stderr := invoke(t, dir, args...)
	if code != 0 {
		t.Fatalf("%v: %d %s", args, code, stderr)
	}
	var got store.Metrics
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	want, err := s.RetroMetrics(context.Background(), got.Since, got.Until, cfg.Limits.SharedPaths)
	if err != nil {
		t.Fatal(err)
	}
	// The command also adds the current tree's duplicate measurement.
	groups, err := measureDuplicates(cfg.Project.Path)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range engine.DuplicateValues(groups) {
		want.Values[name] = store.Metric{Value: value, Runs: []int64{}}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("JSON round trip: got %+v want %+v", got, want)
	}
	duration := 7 * 24 * time.Hour
	if strings.Contains(strings.Join(args, " "), "36h") {
		duration = 36 * time.Hour
	}
	if got.Until.Sub(got.Since) != duration {
		t.Fatalf("window: %+v", got)
	}
	metric, ok := got.Values["ready_wait_min@g/wait"]
	if !ok || len(metric.Runs) != 0 {
		t.Fatalf("configuration shared paths not applied: %+v (present %v)", metric, ok)
	}
}

func seedRetroAttempt(t *testing.T, s *store.Store) time.Time {
	ctx := context.Background()
	if err := s.AddGoal(ctx, graph.Goal{ID: "g", Title: "goal", Spec: "spec"}, []graph.Task{
		{GoalID: "g", ID: "work", Title: "work", Spec: "한글abc", Status: graph.ReadyStatus, Touches: []string{"core/"}, Allowed: []string{"core/**"}},
	}, nil); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	for i, model := range []string{"A", "B"} {
		id, err := s.StartRun(ctx, store.Run{GoalID: "g", TaskID: "work", Attempt: 1, Round: i + 1, Stage: "implement", StartedAt: at.Add(time.Duration(i) * time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AppendEvent(ctx, id, "model_response", fmt.Sprintf(`{"Provider":"codex","Model":%q,"Usage":{"Input":100,"CachedInput":40,"Output":10,"Known":{"Input":true,"CachedInput":true,"Output":true}}}`, model), at); err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(ctx, id, "succeeded", "", "", at.Add(time.Duration(i+1)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	id, err := s.StartRun(ctx, store.Run{GoalID: "g", TaskID: "work", Attempt: 1, Stage: "merge", StartedAt: at.Add(2 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", "", at.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	return at
}
