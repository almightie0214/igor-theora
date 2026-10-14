package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestRetroMetricsCommand(t *testing.T) {
	dir, s := projectStore(t)
	ctx := context.Background()
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Limits.SharedPaths = []string{"shared/"}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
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

func TestRetroMetricsArguments(t *testing.T) {
	dir := t.TempDir()
	for _, value := range []string{"bad", "0d", "-1h", "999999999999999999999d", "7dextra", "", "1h2d"} {
		code, _, stderr := invoke(t, dir, "retro", "metrics", "--since="+value, "--json")
		if code != 2 || !strings.Contains(stderr, "--since") {
			t.Errorf("--since=%q: %d %s", value, code, stderr)
		}
	}
	for _, args := range [][]string{{"status", "--since=7d"}, {"retro", "metrics", "extra"}, {"usage", "--json"}} {
		code, _, _ := invoke(t, dir, args...)
		if code != 2 {
			t.Errorf("accepted %v: %d", args, code)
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

func TestRetroMetricsJSONShape(t *testing.T) {
	original := store.Metrics{Since: time.Unix(0, 0).UTC(), Until: time.Unix(60, 0).UTC(), Values: map[string]store.Metric{"a": {Value: 1.23, Runs: []int64{2, 5}}}}
	var out bytes.Buffer
	if err := retroMetricsOutput(&out, original, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"since"`) || !strings.Contains(out.String(), `"runs":[2,5]`) {
		t.Fatal(out.String())
	}
	var decoded store.Metrics
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(original, decoded) {
		t.Fatalf("got %+v", decoded)
	}
}
