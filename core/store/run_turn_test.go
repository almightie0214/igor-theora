package store

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestRunTurn(t *testing.T) {
	t.Run("empty and invalid inputs", checkRunTurnEmpty)
	t.Run("notes requests prepare and filters", checkRunTurnQuery)
	t.Run("tree replacement split and reopen boundaries", checkRunTurnBoundaries)
}

func checkRunTurnEmpty(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	ref := addTasks(t, s)
	if got, err := s.ImplementRunTurns(ctx, graph.TaskRef{}, 1); err != nil || len(got) != 0 {
		t.Fatalf("empty ref: %+v %v", got, err)
	}
	if got, err := s.ImplementRunTurns(ctx, ref, 0); err != nil || len(got) != 0 {
		t.Fatalf("zero attempt: %+v %v", got, err)
	}
	if got, err := s.ImplementRunTurns(ctx, ref, 1); err != nil || len(got) != 0 {
		t.Fatalf("no runs: %+v %v", got, err)
	}
}

func checkRunTurnQuery(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	ref := addTasks(t, s)
	at := time.Date(2026, 11, 25, 1, 0, 0, 0, time.UTC)

	prep1 := seedRun(t, s, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "prepare", StartedAt: at}, "succeeded", "")
	// Failed/interrupted prepare must not replace the latest succeeded prepare ID.
	_ = seedRun(t, s, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "prepare", StartedAt: at}, "interrupted", graph.Interrupted)

	// Run 1: combined model_start + run_turn note, run_tree, real request.
	r1 := seedRun(t, s, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at}, "failed", graph.ProviderUnavailable)
	mustAppendEvent(t, s, r1, "note", `{"model_start":{"Provider":"codex","Model":"m1"},"run_turn":{"entry":"fresh","streak":0}}`, at)
	mustAppendEvent(t, s, r1, "note", `{"run_tree":{"start_tree":"tree-1"}}`, at)
	mustAppendEvent(t, s, r1, "model_request", `{"Model":"m1","Items":[]}`, at)

	// Child lane run and non-implement stage runs must be excluded.
	_ = seedRun(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, ParentRun: r1, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at}, "succeeded", "")
	_ = seedRun(t, s, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "capture", StartedAt: at}, "succeeded", "")

	// Run 2: refresh-only and checkpoint-only requests must report HasRequest=false; merge_aborted=true.
	r2 := seedRun(t, s, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at}, "interrupted", graph.Interrupted)
	mustAppendEvent(t, s, r2, "note", `{"model_start":{"Provider":"codex","Model":"m2"},"run_turn":{"entry":"continue","streak":1}}`, at)
	mustAppendEvent(t, s, r2, "note", `{"merge_aborted":true}`, at)
	mustAppendEvent(t, s, r2, "model_request", `{"Model":"m2","Refresh":true}`, at)
	mustAppendEvent(t, s, r2, "model_request", `{"Model":"m2","OutputSchema":{"type":"object"}}`, at)
	mustAppendEvent(t, s, r2, "model_request", `{not-json`, at)

	// Run 3: no notes at all, explicit Refresh:false counts as a real request; merge_aborted:false does not count.
	r3 := seedRun(t, s, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 2, Stage: "implement", StartedAt: at}, "succeeded", "")
	mustAppendEvent(t, s, r3, "note", `{"merge_aborted":false}`, at)
	mustAppendEvent(t, s, r3, "model_request", `{"Model":"m2","Refresh":false}`, at)

	// Other attempt and other task runs must be excluded.
	_ = seedRun(t, s, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 2, Round: 1, Stage: "implement", StartedAt: at}, "succeeded", "")
	_ = seedRun(t, s, Run{GoalID: ref.GoalID, TaskID: "T-2", Attempt: 1, Round: 1, Stage: "implement", StartedAt: at}, "succeeded", "")

	got, err := s.ImplementRunTurns(ctx, ref, 1)
	if err != nil {
		t.Fatal(err)
	}
	want := []ImplementRunTurn{
		{
			ID: r1, Round: 1, Status: "failed", Failure: graph.ProviderUnavailable, PrepareID: prep1,
			Turn: &RunTurnNote{Entry: "fresh", Streak: 0}, ModelProvider: "codex", ModelName: "m1",
			StartTree: "tree-1", MergeAborted: false, HasRequest: true,
		},
		{
			ID: r2, Round: 1, Status: "interrupted", Failure: graph.Interrupted, PrepareID: prep1,
			Turn: &RunTurnNote{Entry: "continue", Streak: 1}, ModelProvider: "codex", ModelName: "m2",
			StartTree: "", MergeAborted: true, HasRequest: false,
		},
		{
			ID: r3, Round: 2, Status: "succeeded", Failure: "", PrepareID: prep1,
			Turn: nil, ModelProvider: "", ModelName: "",
			StartTree: "", MergeAborted: false, HasRequest: true,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ImplementRunTurns =\n%+v\nwant\n%+v", got, want)
	}
}

func checkRunTurnBoundaries(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "run-turn.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ref := addTasks(t, s)
	at := time.Date(2026, 11, 25, 2, 0, 0, 0, time.UTC)

	// Life 1 before reopen: must be excluded after reopen.
	oldPrep := seedRun(t, s, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "prepare", StartedAt: at}, "succeeded", "")
	oldImpl := seedRun(t, s, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at}, "interrupted", graph.Interrupted)
	mustAppendEvent(t, s, oldImpl, "note", `{"operator_action":{"action":"reopen"}}`, at)
	_ = oldPrep

	// Life 2: prepare 1 -> implement 1 -> prepare 2 (tree replacement / split re-prepare).
	_ = seedRun(t, s, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "prepare", StartedAt: at}, "succeeded", "")
	rBefore := seedRun(t, s, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at}, "interrupted", graph.Interrupted)
	mustAppendEvent(t, s, rBefore, "note", `{"model_start":{"Provider":"codex","Model":"m1"},"run_turn":{"entry":"fresh","streak":0}}`, at)
	mustAppendEvent(t, s, rBefore, "model_request", `{"Model":"m1"}`, at)
	prep2 := seedRun(t, s, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "prepare", StartedAt: at}, "succeeded", "")

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	got, err := s.ImplementRunTurns(ctx, ref, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != rBefore || got[0].PrepareID != prep2 {
		t.Fatalf("after reopen + tree replacement: got %+v, want single run %d with PrepareID %d", got, rBefore, prep2)
	}
}

func seedRun(t *testing.T, s *Store, run Run, status string, fail graph.Failure) int64 {
	t.Helper()
	ctx := context.Background()
	id, err := s.StartRun(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	if status != "running" {
		if err := s.FinishRun(ctx, id, status, fail, `{}`, run.StartedAt.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func mustAppendEvent(t *testing.T, s *Store, runID int64, kind, payload string, at time.Time) {
	t.Helper()
	if err := s.AppendEvent(context.Background(), runID, kind, payload, at); err != nil {
		t.Fatal(err)
	}
}
