package store

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRunEvents(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"RunFinishRoundTrip", checkRunFinishRoundTrip},
		{"RunAndEventRejections", checkRunAndEventRejections},
		{"EventsAreAppendOnly", checkEventsAreAppendOnly},
		{"UnpublishedLineMeasures", checkUnpublishedLineMeasures},
		{"NoticeReadsByRun", checkNoticeReadsByRun},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkRunFinishRoundTrip(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	for _, ending := range []struct {
		status  string
		failure graph.Failure
	}{
		{"succeeded", ""}, {"interrupted", graph.Interrupted}, {"failed", graph.ProviderUnavailable}, {"failed", graph.CompactionFailed}, {"failed", graph.ConflictUnresolved},
	} {
		want := Run{GoalID: "g", TaskID: "a", Attempt: 1, Round: 1, Stage: "gate", StartedAt: at, Worktree: "tree", BaseCommit: "base", CandidateCommit: "candidate", MergedCommit: "merged"}
		id, err := s.StartRun(ctx, want)
		if err != nil {
			t.Fatal(err)
		}
		want.ID, want.Status, want.Failure = id, ending.status, ending.failure
		want.FinishedAt, want.Result, want.Usage = at.Add(time.Minute), `{"exit":0}`, Usage{Input: 12, Output: 7, CachedInput: 5}
		if err := s.FinishRun(ctx, id, want.Status, want.Failure, want.Result, want.Usage, want.FinishedAt); err != nil {
			t.Fatal(err)
		}
		got, err := s.LastRun(ctx, ref, "gate")
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("run = %+v, %v; want %+v", got, err, want)
		}
		if err := s.FinishRun(ctx, id, "failed", graph.GateFailed, "changed", Usage{}, at); !errors.Is(err, ErrRunAlreadyFinished) {
			t.Fatalf("closed run rewritten: %v", err)
		}
		got, err = s.LastRun(ctx, ref, "gate")
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("repeated finish changed evidence: %+v, %v; want %+v", got, err, want)
		}
	}
	if err := s.FinishRun(ctx, 999, "succeeded", "", "{}", Usage{}, at); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("missing run finish: %v", err)
	}
}

func checkRunAndEventRejections(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	if _, err := s.LastRun(ctx, ref, "implement"); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("missing run: %v", err)
	}
	run := Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "prepare", StartedAt: time.Now()}
	id, err := s.StartRun(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Run){
		func(r *Run) { r.TaskID = "missing" }, func(r *Run) { r.Stage = "unknown" },
		func(r *Run) { r.ID = id }, func(r *Run) { r.Status = "succeeded" }, func(r *Run) { r.Attempt = 0 },
	} {
		bad := run
		change(&bad)
		if _, err := s.StartRun(ctx, bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	before, err := s.LastRun(ctx, ref, "prepare")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		status  string
		failure graph.Failure
		usage   Usage
	}{
		{"running", "", Usage{}}, {"failed", "unknown", Usage{}}, {"succeeded", graph.GateFailed, Usage{}}, {"succeeded", graph.ConflictUnresolved, Usage{}},
		{"interrupted", "", Usage{}}, {"succeeded", "", Usage{Input: -1}},
		{"succeeded", "", Usage{CachedInput: -1}},
	} {
		if err := s.FinishRun(ctx, id, test.status, test.failure, "{}", test.usage, time.Now()); err == nil {
			t.Fatalf("accepted %+v", test)
		}
	}
	after, err := s.LastRun(ctx, ref, "prepare")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("invalid finish changed run: %+v %v", after, err)
	}
	if err := s.AppendEvent(ctx, id, "unknown", "{}", time.Now()); err == nil {
		t.Fatal("unknown event kind accepted")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.AppendEvent(cancelled, id, "note", "{}", time.Now()); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled append: %v", err)
	}
	events, err := s.Events(ctx, id)
	if err != nil || len(events) != 0 {
		t.Fatalf("rejected events stored: %+v %v", events, err)
	}
}

func checkEventsAreAppendOnly(t *testing.T) {
	typ := reflect.TypeOf((*Store)(nil))
	for i := 0; i < typ.NumMethod(); i++ {
		name := typ.Method(i).Name
		if strings.Contains(name, "Event") && (strings.Contains(name, "Update") || strings.Contains(name, "Delete") || strings.Contains(name, "Remove")) {
			t.Fatalf("event mutation API: %s", name)
		}
	}
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if err := s.AppendEvent(ctx, id, "note", `{"text":"raw"}`, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	events, err := s.Events(ctx, id)
	if err != nil || len(events) != 100 {
		t.Fatalf("events: %d %v", len(events), err)
	}
	var seq int64
	for _, event := range events {
		if event.Seq <= seq || event.Payload != `{"text":"raw"}` {
			t.Fatalf("bad event: %+v", event)
		}
		seq = event.Seq
	}
}

type lineMeasureFixture struct {
	t                   *testing.T
	s                   *Store
	ref                 graph.TaskRef
	at                  time.Time
	landed, other, done int64
}

func newLineMeasureFixture(t *testing.T) *lineMeasureFixture {
	s := newStore(t)
	f := &lineMeasureFixture{t: t, s: s, ref: addTasks(t, s), at: time.Date(2026, 10, 20, 1, 0, 0, 0, time.UTC)}
	ctx := context.Background()
	if err := s.AddGoal(ctx, graph.Goal{ID: "h", Title: "done goal", Spec: "spec"}, []graph.Task{
		{GoalID: "h", ID: "d", Title: "done", Spec: "d spec", Status: graph.ReadyStatus},
	}, nil); err != nil {
		t.Fatal(err)
	}
	for _, tr := range []graph.Transition{
		{From: graph.ReadyStatus, To: graph.Running, Attempt: 1},
		{From: graph.Running, To: graph.Done, Attempt: 1, MergedCommit: "d"},
	} {
		if err := s.ApplyTransition(ctx, graph.TaskRef{GoalID: "h", ID: "d"}, tr, f.at); err != nil {
			t.Fatal(err)
		}
	}
	for _, run := range []struct {
		goal, task string
		id         *int64
	}{{"h", "d", &f.done}, {f.ref.GoalID, f.ref.ID, &f.landed}, {"g", "b", &f.other}} {
		id, err := s.StartRun(ctx, Run{GoalID: run.goal, TaskID: run.task, Attempt: 1, Stage: "merge", StartedAt: f.at})
		if err != nil {
			t.Fatal(err)
		}
		*run.id = id
	}
	return f
}

func (f *lineMeasureFixture) note(runID int64, payload string) int64 {
	if err := f.s.AppendEvent(context.Background(), runID, "note", payload, f.at); err != nil {
		f.t.Fatal(err)
	}
	events, err := f.s.Events(context.Background(), runID)
	if err != nil {
		f.t.Fatal(err)
	}
	return events[len(events)-1].Seq
}

func measureNote(commit string) string {
	return fmt.Sprintf(`{"merge_validated":{"head":"head","commit":%q,"measure":{"core_lines":5001,"core_package_lines":2001,"cmd_theora_lines":2001,"package":"core/store"}}}`, commit)
}

func lineStepNote(commit string, validation int64, keyed bool) string {
	keys := "{}"
	if keyed {
		keys = `{"core_lines":{"lines":5001,"from":5000,"to":5000}}`
	}
	return fmt.Sprintf(`{"line_step":{"commit":%q,"package":"core/store","task":{"goal":"g","id":"b"},"validation_seq":%d,"keys":%s}}`, commit, validation, keys)
}

// Line step notes are read from merge runs by the events run index: a merge
// run's notes come in seq order and another stage's note never appears.
func checkNoticeReadsByRun(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	at := time.Date(2026, 10, 20, 1, 0, 0, 0, time.UTC)
	mergeRun := lineStepRun(t, s, ref, "merge")
	otherRun := lineStepRun(t, s, ref, "implement")
	noteLineStep(t, s, mergeRun, lineStepKeyed("a", "core_lines", 5001), at)
	noteLineStep(t, s, otherRun, lineStepKeyed("b", "cmd_theora_lines", 2001), at)
	noteLineStep(t, s, mergeRun, lineStepKeyed("c", "cmd_theora_lines", 2001), at)
	steps, err := s.LineSteps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 || steps[0].Key != "core_lines" || steps[1].Key != "cmd_theora_lines" || steps[0].EventSeq >= steps[1].EventSeq {
		t.Fatalf("steps = %+v", steps)
	}
	for _, step := range steps {
		if step.Task.GoalID != "g" || step.Task.ID != "b" || step.TaskSeq == 0 || step.To != 5000 {
			t.Fatalf("step = %+v", step)
		}
	}
}

func lineStepRun(t *testing.T, s *Store, ref graph.TaskRef, stage string) int64 {
	id, err := s.StartRun(context.Background(), Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: stage, StartedAt: time.Date(2026, 10, 20, 1, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func noteLineStep(t *testing.T, s *Store, run int64, payload string, at time.Time) {
	if err := s.AppendEvent(context.Background(), run, "note", payload, at); err != nil {
		t.Fatal(err)
	}
}

func lineStepKeyed(commit, key string, lines int) string {
	return fmt.Sprintf(`{"line_step":{"commit":%q,"package":"core/store","task":{"goal":"g","id":"b"},"keys":{%q:{"lines":%d,"from":0,"to":5000}}}}`, commit, key, lines)
}

func checkUnpublishedLineMeasures(t *testing.T) {
	f := newLineMeasureFixture(t)
	first := f.note(f.landed, measureNote("a"))
	f.note(f.landed, measureNote("a"))
	f.note(f.other, measureNote("b"))
	f.note(f.other, lineStepNote("b", 0, true))
	third := f.note(f.other, measureNote("c"))
	f.note(f.other, lineStepNote("c", third, false))
	f.note(f.done, measureNote("d"))
	f.note(f.landed, `{"merge_validated":{"head":"head","commit":"e"}}`)
	// The events insert trigger reads every note payload as JSON, so a payload
	// that is not JSON can only reach the table while that trigger is absent.
	if _, err := f.s.db.Exec("DROP TRIGGER model_usage_add"); err != nil {
		t.Fatal(err)
	}
	f.note(f.landed, `{"text":`)
	want := []LineMeasure{{Commit: "a", Package: "core/store", EventSeq: first, Task: f.ref,
		Lines: map[string]int{"core_lines": 5001, "core_package_lines": 2001, "cmd_theora_lines": 2001}}}
	got, err := f.s.UnpublishedLineMeasures(context.Background())
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("unpublished measures = %+v, %v; want %+v", got, err, want)
	}
	want = append(want, LineMeasure{Commit: "f", Package: "core/store", EventSeq: f.note(f.landed, measureNote("f")), Task: f.ref,
		Lines: map[string]int{"core_lines": 5001, "core_package_lines": 2001, "cmd_theora_lines": 2001}})
	f.note(f.other, lineStepNote("f", third, false))
	if got, err := f.s.UnpublishedLineMeasures(context.Background()); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("other validation seq retired a commit: %+v, %v; want %+v", got, err, want)
	}
}
