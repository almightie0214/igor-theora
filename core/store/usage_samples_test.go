package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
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
	goal, task, attempt, round := "g", "a", 3, 2
	if parent != 0 {
		goal, task, attempt, round = LanesGoal, LanesTask, 1, 1
	}
	id, err := s.StartRun(context.Background(), Run{GoalID: goal, TaskID: task, ParentRun: parent, Attempt: attempt, Round: round, Stage: stage, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func appendSample(t *testing.T, s *Store, id int64, kind, payload string, at time.Time) int64 {
	if err := s.AppendEvent(context.Background(), id, kind, payload, at); err != nil {
		t.Fatal(err)
	}
	seq, err := s.ScreenLastSeq(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return seq
}

func collectSamples(t *testing.T, s *Store, from, to *time.Time, through *int64) ([]UsageSample, int64) {
	got := []UsageSample{}
	upper, err := s.UsageSamples(context.Background(), from, to, through, func(sample UsageSample) error {
		got = append(got, sample)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got, upper
}

func checkSampleProjection(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	parent := sampleRun(t, s, 0, "implement", at.Add(-time.Hour))
	child := sampleRun(t, s, parent, "implement", at)
	grandchild := sampleRun(t, s, child, "review", at)
	first := appendSample(t, s, parent, "model_response", `{"Provider":"a","Model":"m","Account":"a-1","Effort":"high","ServiceTier":"fast","Status":"completed","Usage":{"Input":100,"CachedInput":40,"Output":10,"CacheWrite5m":2,"CacheWrite1h":3,"Known":{"Input":true,"CachedInput":true,"Output":true,"CacheWrite5m":true,"CacheWrite1h":true},"CacheWriteTotal":5},"Cache":{"PrevInput":80,"PrevInputKnown":true,"Add":{"input":900000,"cached":900000,"write":900000}},"Items":[{"text":"private-body"}],"Error":"private-body","Tried":[{"Provider":"b","Model":"n","Account":"b-1","ErrorCode":"limit","Usage":{"Input":20,"CachedInput":4,"Output":2,"Known":{"Input":true},"CacheWriteTotal":0}}]}`, at)
	second := appendSample(t, s, child, "model_response", `{"Provider":"b","Model":"n","Account":"b-2","Refresh":true,"Status":"completed","Usage":{"Input":30,"CachedInput":10,"Output":1},"Tried":null}`, at)
	third := appendSample(t, s, grandchild, "note", `{"provider_tried":[{"Provider":"b","Model":"n","Account":"b-1","ErrorCode":"failed","Usage":{"Input":7,"Output":1}},{"Usage":{"Input":5,"CachedInput":2}}],"error":"private-body"}`, at)
	appendSample(t, s, parent, "note", `{"provider_tried":null,"other":"private-body"}`, at)
	appendSample(t, s, parent, "model_request", `{"Items":[{"text":"private-body"}],"Usage":{"Input":99999}}`, at)
	if err := s.FinishRun(ctx, parent, "succeeded", "", "{}", Usage{Input: 800000, CachedInput: 700000, Output: 600000}, at); err != nil {
		t.Fatal(err)
	}
	before, err := s.Events(ctx, parent)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := collectSamples(t, s, nil, nil, nil)
	if len(got) != 5 {
		t.Fatalf("samples: %+v", got)
	}
	want := []UsageSample{
		{Seq: first, RunID: parent, At: at, Goal: "g", Task: "a", Stage: "implement", Attempt: 3, Round: 2,
			EventKind: "model_response", RequestKind: "response", Provider: new("a"), Model: new("m"), Account: new("a-1"), Effort: new("high"), ServiceTier: new("fast"), Status: new("completed"),
			Usage: SampleUsage{Input: 100, CachedInput: 40, Output: 10, CacheWrite5m: 2, CacheWrite1h: 3, Known: &UsageKnown{Input: true, CachedInput: true, Output: true, CacheWrite5m: true, CacheWrite1h: true}, CacheWriteTotal: new(int64(5))}, PrevInput: new(int64(80)), PrevInputKnown: new(true)},
		{Seq: first, Position: 1, RunID: parent, At: at, Goal: "g", Task: "a", Stage: "implement", Attempt: 3, Round: 2,
			EventKind: "model_response", RequestKind: "tried", Provider: new("b"), Model: new("n"), Account: new("b-1"), ErrorCode: new("limit"),
			Usage: SampleUsage{Input: 20, CachedInput: 4, Output: 2, Known: &UsageKnown{Input: true}, CacheWriteTotal: new(int64(0))}},
		{Seq: second, RunID: child, ParentRun: parent, At: at, Goal: "g", Task: "a", Stage: "implement", Attempt: 3, Round: 2,
			EventKind: "model_response", RequestKind: "refresh", Provider: new("b"), Model: new("n"), Account: new("b-2"), Status: new("completed"), Usage: SampleUsage{Input: 30, CachedInput: 10, Output: 1}},
		{Seq: third, Position: 1, RunID: grandchild, ParentRun: child, At: at, Goal: "g", Task: "a", Stage: "review", Attempt: 3, Round: 2,
			EventKind: "note", RequestKind: "tried", Provider: new("b"), Model: new("n"), Account: new("b-1"), ErrorCode: new("failed"), Usage: SampleUsage{Input: 7, Output: 1}},
		{Seq: third, Position: 2, RunID: grandchild, ParentRun: child, At: at, Goal: "g", Task: "a", Stage: "review", Attempt: 3, Round: 2,
			EventKind: "note", RequestKind: "tried", Usage: SampleUsage{Input: 5, CachedInput: 2}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("recorded samples:\n%+v\nwant:\n%+v", got, want)
	}
	encoded, err := json.Marshal(got)
	if err != nil || strings.Contains(string(encoded), "private-body") || strings.Contains(string(encoded), "900000") {
		t.Fatalf("body or Add exposed: %s %v", encoded, err)
	}
	after, err := s.Events(ctx, parent)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("read changed events: %+v %v", after, err)
	}
}

func checkSampleAvailability(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	id := sampleRun(t, s, 0, "implement", at)
	cases := []struct {
		payload   string
		known     *UsageKnown
		write     *int64
		prevKnown *bool
	}{
		{`{"Usage":{"Input":100,"CachedInput":0},"Cache":{"PrevInput":80}}`, nil, nil, nil},
		{`{"Usage":{"Input":100,"CachedInput":0,"Known":{"Input":true}},"Cache":{"PrevInput":80,"PrevInputKnown":false}}`, &UsageKnown{Input: true}, nil, new(bool)},
		{`{"Usage":{"Input":100,"CachedInput":0,"Known":{"Input":true,"CachedInput":true},"CacheWriteTotal":0},"Cache":{"PrevInput":80,"PrevInputKnown":true}}`, &UsageKnown{Input: true, CachedInput: true}, new(int64), new(true)},
		{`{"Usage":{"Input":100,"CachedInput":0,"Known":{},"CacheWrite5m":3},"Cache":{"PrevInput":80}}`, &UsageKnown{}, nil, nil},
	}
	for _, tc := range cases {
		appendSample(t, s, id, "model_response", tc.payload, at)
	}
	got, _ := collectSamples(t, s, nil, nil, nil)
	for i, tc := range cases {
		if got[i].Usage.Input != 100 || got[i].Usage.CachedInput != 0 || !reflect.DeepEqual(got[i].Usage.Known, tc.known) || !reflect.DeepEqual(got[i].Usage.CacheWriteTotal, tc.write) || !reflect.DeepEqual(got[i].PrevInputKnown, tc.prevKnown) || *got[i].PrevInput != 80 {
			t.Errorf("availability %d: %+v", i, got[i])
		}
	}
	if got[3].Usage.CacheWrite5m != 3 || got[3].Usage.CacheWriteTotal != nil {
		t.Fatalf("partial split inferred total: %+v", got[3])
	}
}

func checkSampleBounds(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	at := time.Time{}.Add(-time.Second)
	id := sampleRun(t, s, 0, "implement", at)
	seqs := []int64{}
	for _, sec := range []int{0, 1, 1, 2} {
		seqs = append(seqs, appendSample(t, s, id, "model_response", `{"Usage":{"Input":1}}`, at.Add(time.Duration(sec)*time.Second)))
	}
	zero := int64(0)
	zone := time.FixedZone("offset", 9*3600)
	for _, tc := range []struct {
		name     string
		from, to *time.Time
		through  *int64
		want     []int64
	}{
		{"half open", new(at.Add(time.Second)), new(at.Add(2 * time.Second)), nil, seqs[1:3]},
		{"upper seq", new(at.Add(time.Second)), new(at.Add(2 * time.Second)), &seqs[1], seqs[1:2]},
		{"fraction lower", new(at.Add(1500 * time.Millisecond)), nil, nil, seqs[3:]},
		{"fraction upper", nil, new(at.Add(1500 * time.Millisecond)), nil, seqs[:3]},
		{"zone", new(at.In(zone)), new(at.Add(time.Second).In(zone)), nil, seqs[:1]},
		{"zero upper", nil, nil, &zero, []int64{}},
		{"empty period", new(at.Add(3 * time.Second)), nil, nil, []int64{}},
		{"unbounded", nil, nil, nil, seqs},
		{"zero time lower", new(time.Time{}), nil, nil, seqs[1:]},
		{"zero time upper", nil, new(time.Time{}), nil, seqs[:1]},
		{"offset zero time upper", nil, new(time.Time{}.In(zone)), nil, seqs[:1]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, upper := collectSamples(t, s, tc.from, tc.to, tc.through)
			keys := []int64{}
			for _, sample := range got {
				keys = append(keys, sample.Seq)
			}
			wantUpper := seqs[3]
			if tc.through != nil {
				wantUpper = *tc.through
			}
			if !reflect.DeepEqual(keys, tc.want) || upper != wantUpper {
				t.Fatalf("keys %v upper %d; want %v upper %d", keys, upper, tc.want, wantUpper)
			}
		})
	}
}

func checkSampleSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "samples.sqlite3")
	writer, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	addTasks(t, writer)
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	id := sampleRun(t, writer, 0, "implement", at)
	first := appendSample(t, writer, id, "model_response", `{"Usage":{"Input":1}}`, at)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	writer, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	checkSampleIndex(t, writer, 1)
	if _, err := writer.db.Exec("DROP INDEX events_kind_at_seq"); err != nil {
		t.Fatal(err)
	}
	reader, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var seen int
	upper, err := reader.UsageSamples(context.Background(), nil, nil, nil, func(sample UsageSample) error {
		seen++
		return writer.AppendEvent(context.Background(), id, "model_response", `{"Usage":{"Input":2}}`, at)
	})
	if err != nil || seen != 1 || upper != first {
		t.Fatalf("snapshot %d %d %v", seen, upper, err)
	}
	got, _ := collectSamples(t, reader, nil, nil, &upper)
	if len(got) != 1 {
		t.Fatalf("pinned: %+v", got)
	}
	got, next := collectSamples(t, reader, nil, nil, nil)
	if len(got) != 2 || next <= upper || got[0].Usage.Input != 1 || got[1].Usage.Input != 2 {
		t.Fatalf("next: %+v %d", got, next)
	}
	checkSampleIndex(t, reader, 0)
}

func checkSampleIndex(t *testing.T, s *Store, want int) {
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='events_kind_at_seq'").Scan(&count); err != nil || count != want {
		t.Fatalf("period index: %d %v; want %d", count, err, want)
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
	negative := int64(-1)
	for _, tc := range []struct {
		from, to *time.Time
		through  *int64
	}{
		{&at, &at, nil}, {new(at.Add(time.Second)), &at, nil}, {nil, nil, &negative},
		{new(time.Time{}), new(time.Time{}), nil}, {&at, new(time.Time{}), nil},
	} {
		if _, err := s.UsageSamples(ctx, tc.from, tc.to, tc.through, visit); err == nil {
			t.Error("accepted invalid bounds")
		}
	}
	if _, err := s.UsageSamples(ctx, nil, nil, nil, nil); err == nil {
		t.Error("accepted nil visitor")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.UsageSamples(canceled, nil, nil, nil, visit); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	stop := errors.New("stop")
	if _, err := s.UsageSamples(ctx, nil, nil, nil, func(UsageSample) error { return stop }); !errors.Is(err, stop) {
		t.Fatalf("visitor error: %v", err)
	}
	got, _ := collectSamples(t, s, nil, nil, nil)
	if len(got) != 1 {
		t.Fatalf("read after rollback: %+v", got)
	}
	appendSample(t, s, id, "model_response", `{"Usage":{"Input":"invalid"}}`, at)
	if _, err := s.UsageSamples(ctx, nil, nil, nil, visit); err == nil {
		t.Error("invalid numeric record became zero")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UsageSamples(ctx, nil, nil, nil, visit); err == nil {
		t.Error("SQL error became empty samples")
	}
}
