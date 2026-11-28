package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestUsageSamples(t *testing.T) {
	t.Run("projection", checkSampleProjection)
	t.Run("availability", checkSampleAvailability)
	t.Run("bounds", checkSampleBounds)
	t.Run("snapshot", checkSampleSnapshot)
	t.Run("errors", checkSampleErrors)
}

func sampleRun(t *testing.T, s *Store, parent int64, stage string, at time.Time) int64 {
	goal, task, attempt, round := "G-1", "T-1", 3, 2
	if parent != 0 {
		goal, task, attempt, round = LanesGoal, LanesTask, 1, 1
	}
	id, err := s.StartRun(context.Background(), Run{GoalID: goal, TaskID: task, ParentRun: parent, Attempt: attempt, Round: round, Stage: stage, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func appendSample(t *testing.T, s *Store, id int64, kind, payload string, at time.Time) {
	t.Helper()
	if err := s.AppendEvent(context.Background(), id, kind, payload, at); err != nil {
		t.Fatal(err)
	}
}

func collectSamples(t *testing.T, s *Store, from, to *time.Time) []UsageSample {
	got := []UsageSample{}
	if err := s.UsageSamples(context.Background(), from, to, func(sample UsageSample) error {
		got = append(got, sample)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return got
}

// Each model call is one usage row; the root run supplies its Task, attempt and round.
func checkSampleProjection(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	parent := sampleRun(t, s, 0, "implement", at.Add(-time.Hour))
	child := sampleRun(t, s, parent, "implement", at)
	appendSample(t, s, parent, "model_response", `{"Provider":"a","Model":"m","Account":"a-1","Effort":"high","ServiceTier":"fast","Status":"completed","Usage":{"Input":100,"CachedInput":40,"Output":10,"CacheWrite5m":2,"CacheWrite1h":3,"Known":{"Input":true,"CachedInput":true,"Output":true,"CacheWrite5m":true,"CacheWrite1h":true}},"Cache":{"PrevInput":80,"PrevInputKnown":true},"Tried":[{"Provider":"b","Model":"n","Account":"b-1","Usage":{"Input":20,"CachedInput":4,"Output":2,"Known":{"Input":true,"CachedInput":true,"Output":true}}}]}`, at)
	appendSample(t, s, child, "model_response", `{"Provider":"b","Model":"n","Account":"b-2","Refresh":true,"Status":"completed","Usage":{"Input":30,"CachedInput":10,"Output":1,"Known":{"Input":true,"CachedInput":true,"Output":true}},"Tried":null}`, at)
	appendSample(t, s, parent, "note", `{"provider_tried":[{"Provider":"b","Model":"n","Account":"b-1","Status":"failed","Usage":{"Input":7,"Output":1,"Known":{"Input":true,"Output":true}}}]}`, at)
	appendSample(t, s, parent, "model_request", `{"Usage":{"Input":99999}}`, at)
	got := collectSamples(t, s, nil, nil)
	if len(got) != 4 {
		t.Fatalf("samples: %+v", got)
	}
	want := []UsageSample{
		{At: at, Goal: "G-1", Task: "T-1", Stage: "implement", Attempt: 3, Round: 2,
			RequestKind: "response", Provider: new("a"), Model: new("m"), Account: new("a-1"), Effort: new("high"), ServiceTier: new("fast"), Status: new("completed"),
			Usage: SampleUsage{Input: new(int64(100)), CachedInput: new(int64(40)), Output: new(int64(10)), CacheWrite5m: new(int64(2)), CacheWrite1h: new(int64(3))}, PrevInput: new(int64(80))},
		{At: at, Goal: "G-1", Task: "T-1", Stage: "implement", Attempt: 3, Round: 2,
			RequestKind: "tried", Provider: new("b"), Model: new("n"), Account: new("b-1"),
			Usage: SampleUsage{Input: new(int64(20)), CachedInput: new(int64(4)), Output: new(int64(2))}},
		{At: at, Goal: "G-1", Task: "T-1", Stage: "implement", Attempt: 3, Round: 2,
			RequestKind: "refresh", Provider: new("b"), Model: new("n"), Account: new("b-2"), Status: new("completed"), Usage: SampleUsage{Input: new(int64(30)), CachedInput: new(int64(10)), Output: new(int64(1))}},
		{At: at, Goal: "G-1", Task: "T-1", Stage: "implement", Attempt: 3, Round: 2,
			RequestKind: "tried", Provider: new("b"), Model: new("n"), Account: new("b-1"), Status: new("failed"),
			Usage: SampleUsage{Input: new(int64(7)), Output: new(int64(1))}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("recorded samples:\n%+v\nwant:\n%+v", got, want)
	}
}

// An unrecorded count stays NULL, which is not an observed zero.
func checkSampleAvailability(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	id := sampleRun(t, s, 0, "implement", at)
	for _, payload := range []string{
		`{"Usage":{"Input":100,"CachedInput":0},"Cache":{"PrevInput":80}}`,
		`{"Usage":{"Input":100,"CachedInput":0,"Known":{"Input":true}},"Cache":{"PrevInput":80}}`,
		`{"Usage":{"Input":100,"CachedInput":0,"Known":{"Input":true,"CachedInput":true}},"Cache":{"PrevInput":80,"PrevInputKnown":true}}`,
		`{"Usage":{"Input":100,"CachedInput":0,"Known":{},"CacheWrite5m":3},"Cache":{"PrevInput":80}}`,
	} {
		appendSample(t, s, id, "model_response", payload, at)
	}
	got := collectSamples(t, s, nil, nil)
	for i, want := range []SampleUsage{
		{},
		{Input: new(int64(100))},
		{Input: new(int64(100)), CachedInput: new(int64(0))},
		{},
	} {
		if !reflect.DeepEqual(got[i].Usage, want) {
			t.Errorf("availability %d: %+v want %+v", i, got[i].Usage, want)
		}
	}
	for i, want := range []*int64{nil, nil, new(int64(80)), nil} {
		if !reflect.DeepEqual(got[i].PrevInput, want) {
			t.Errorf("previous input %d: %+v want %+v", i, got[i].PrevInput, want)
		}
	}
}

func checkSampleBounds(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	at := time.Time{}.Add(-time.Second)
	id := sampleRun(t, s, 0, "implement", at)
	for _, sec := range []int{0, 1, 1, 2} {
		appendSample(t, s, id, "model_response", `{"Usage":{"Input":1}}`, at.Add(time.Duration(sec)*time.Second))
	}
	zone := time.FixedZone("offset", 9*3600)
	for _, tc := range []struct {
		name     string
		from, to *time.Time
		want     int
	}{
		{"half open", new(at.Add(time.Second)), new(at.Add(2 * time.Second)), 2},
		{"fraction lower", new(at.Add(1500 * time.Millisecond)), nil, 1},
		{"fraction upper", nil, new(at.Add(1500 * time.Millisecond)), 3},
		{"zone", new(at.In(zone)), new(at.Add(time.Second).In(zone)), 1},
		{"empty period", new(at.Add(3 * time.Second)), nil, 0},
		{"unbounded", nil, nil, 4},
		{"zero time lower", new(time.Time{}), nil, 3},
		{"zero time upper", nil, new(time.Time{}), 1},
		{"offset zero time upper", nil, new(time.Time{}.In(zone)), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := len(collectSamples(t, s, tc.from, tc.to)); got != tc.want {
				t.Fatalf("samples %d; want %d", got, tc.want)
			}
		})
	}
}

// The read transaction holds one snapshot, so a writer's later rows stay for the next read.
func checkSampleSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "samples.sqlite3")
	writer, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	addTasks(t, writer)
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	id := sampleRun(t, writer, 0, "implement", at)
	appendSample(t, writer, id, "model_response", `{"Usage":{"Input":1}}`, at)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	writer, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	reader, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var seen int
	readErr := reader.UsageSamples(context.Background(), nil, nil, func(UsageSample) error {
		seen++
		return writer.AppendEvent(context.Background(), id, "model_response", `{"Usage":{"Input":2}}`, at)
	})
	if readErr != nil || seen != 1 {
		t.Fatalf("snapshot %d %v", seen, readErr)
	}
	if got := len(collectSamples(t, reader, nil, nil)); got != 2 {
		t.Fatalf("next read missed the writer's row: %d", got)
	}
}

func checkSampleErrors(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	id := sampleRun(t, s, 0, "implement", at)
	appendSample(t, s, id, "model_response", `{"Usage":{"Input":1}}`, at)
	ctx := context.Background()
	visit := func(UsageSample) error { return nil }
	for _, tc := range []struct{ from, to *time.Time }{
		{&at, &at}, {new(at.Add(time.Second)), &at},
		{new(time.Time{}), new(time.Time{})}, {&at, new(time.Time{})},
	} {
		if err := s.UsageSamples(ctx, tc.from, tc.to, visit); err == nil {
			t.Error("accepted invalid bounds")
		}
	}
	if err := s.UsageSamples(ctx, nil, nil, nil); err == nil {
		t.Error("accepted nil visitor")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.UsageSamples(canceled, nil, nil, visit); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	stop := errors.New("stop")
	if err := s.UsageSamples(ctx, nil, nil, func(UsageSample) error { return stop }); !errors.Is(err, stop) {
		t.Fatalf("visitor error: %v", err)
	}
	if got := len(collectSamples(t, s, nil, nil)); got != 1 {
		t.Fatalf("read after rollback: %+v", got)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.UsageSamples(ctx, nil, nil, visit); err == nil {
		t.Error("SQL error became empty samples")
	}
}
