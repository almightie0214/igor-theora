package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestLatestTaskLogSnapshot(t *testing.T) {
	reader, writer, ref, a, b := newTaskLogPair(t)
	ctx := context.Background()
	rows, err := reader.db.QueryContext(ctx, latestTaskLogQuery, ref.GoalID, ref.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("missing first run", rows.Err())
	}
	run, event, err := scanTaskLogRow(rows)
	if err != nil || run.ID != a || event == nil {
		t.Fatal(run, event, err)
	}
	newRun := appendTaskLogDuringRead(t, writer, ref, a, b)
	remaining, err := readTaskLog(rows)
	if err != nil {
		t.Fatal(err)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(taskLogRunIDs(remaining), []int64{b}) || !reflect.DeepEqual(taskLogSequences(remaining), []int64{2}) {
		t.Fatal(remaining)
	}
	latest, err := reader.LatestTaskLog(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(taskLogRunIDs(latest), []int64{newRun}) || !reflect.DeepEqual(taskLogSequences(latest), []int64{5}) {
		t.Fatal(latest)
	}
}

func TestLatestTaskLogEmptyAndCanceled(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	rows, err := s.LatestTaskLog(context.Background(), ref)
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.LatestTaskLog(canceled, ref); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
