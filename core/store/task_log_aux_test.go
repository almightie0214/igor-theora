package store

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestLatestTaskLogSkipsCurateAndLand(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC)
	want := []int64{}
	seqs := []int64{}
	// Land can belong to an earlier completed attempt while a newer execution
	// is logged. Interleave it to test boundaries as well as latest selection.
	for i, row := range []struct {
		stage   string
		attempt int
		failed  bool
	}{
		{"implement", 1, false},
		{"implement", 2, false},
		{"curate", 0, false},
		{"land", 1, false},
		{"review", 2, false},
		{"merge", 2, false},
		{"curate", 0, true},
		{"land", 1, true},
	} {
		id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: row.attempt, Stage: row.stage, StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AppendEvent(ctx, id, "note", `{"message":"execution marker"}`, at); err != nil {
			t.Fatal(err)
		}
		status, cause := "succeeded", graph.Failure("")
		if row.failed {
			status, cause = "failed", graph.InternalError
		}
		if err := s.FinishRun(ctx, id, status, cause, `{}`, Usage{}, at); err != nil {
			t.Fatal(err)
		}
		if row.attempt == 2 {
			want = append(want, id)
			seqs = append(seqs, int64(i+1))
		}
		if len(want) == 0 {
			continue
		}
		got, err := s.LatestTaskLog(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(taskLogRunIDs(got), want) || !reflect.DeepEqual(taskLogSequences(got), seqs) {
			t.Fatalf("after %s: rows %+v; want ids %v events %v", row.stage, got, want, seqs)
		}
	}
}
