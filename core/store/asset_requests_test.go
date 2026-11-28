package store

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestAssetRequests(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	start := func(ref graph.TaskRef, attempt int) int64 {
		id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: attempt, Stage: "merge", StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	note := func(id int64, payload string) {
		if err := s.AppendEvent(ctx, id, "note", payload, at); err != nil {
			t.Fatal(err)
		}
	}
	request := assetRequestNote(t, "head", `[{},{}]`)
	one := assetRequestNote(t, "head", `[{}]`)
	partial, done, old, wrong, notDone, noRequest := start(ref, 2), start(ref, 2), start(ref, 1), start(ref, 2), start(graph.TaskRef{GoalID: "G-1", ID: "T-2"}, 2), start(ref, 2)
	second := start(ref, 2)
	note(partial, request)
	note(partial, `{"asset_result":{"index":0,"status":"published"}}`)
	note(partial, `{"asset_result":{"index":0,"status":"published"}}`)
	note(partial, `{"asset_result":{"index":1,"status":"retry"}}`)
	note(partial, `{}`)
	if _, err := s.db.Exec(`UPDATE events SET payload='{not json' WHERE seq=(SELECT MAX(seq) FROM events WHERE run_id=?)`, partial); err != nil {
		t.Fatal(err)
	}
	note(done, one)
	note(done, `{"asset_result":{"index":0,"status":"conflict"}}`)
	note(old, one)
	note(wrong, assetRequestNote(t, "other", `[{}]`))
	note(notDone, one)
	note(noRequest, `{"asset_result":{"index":0,"status":"published"}}`)
	note(noRequest, `{"asset_request":{"commit":"head","manifest":"invalid"}}`)
	note(second, one)
	if _, err := s.db.Exec(`UPDATE tasks SET status='running',attempt=2,merged_commit='head' WHERE goal_id='G-1' AND id='T-1'`); err != nil {
		t.Fatal(err)
	}
	if got, err := s.PendingAssetRequests(ctx); err != nil || len(got) != 0 {
		t.Fatalf("before done: %+v, %v", got, err)
	}
	if _, err := s.db.Exec(`UPDATE tasks SET status='done',attempt=2,merged_commit='head' WHERE goal_id='G-1' AND id='T-1'`); err != nil {
		t.Fatal(err)
	}
	got, err := s.PendingAssetRequests(ctx)
	want := []PendingAssetRequest{{RunID: partial, Ref: ref, Payload: request, Results: []string{
		`{"asset_result":{"index":0,"status":"published"}}`,
		`{"asset_result":{"index":0,"status":"published"}}`,
		`{"asset_result":{"index":1,"status":"retry"}}`,
	}}, {RunID: second, Ref: ref, Payload: one}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("pending requests: %+v, %v; want %+v", got, err, want)
	}
	note(partial, `{"asset_result":{"index":1,"status":"published"}}`)
	note(second, `{"asset_result":{"index":0,"status":"published"}}`)
	if got, err := s.PendingAssetRequests(ctx); err != nil || len(got) != 0 {
		t.Fatalf("completed requests: %+v, %v", got, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.PendingAssetRequests(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled query: %v", err)
	}
	checkAssetRequestErrors(t)
}

func assetRequestNote(t *testing.T, commit, manifest string) string {
	data, err := json.Marshal(map[string]any{"asset_request": map[string]string{"commit": commit, "manifest": manifest}})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func checkAssetRequestErrors(t *testing.T) {
	s, err := Open(t.TempDir() + "/closed.sqlite3")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PendingAssetRequests(context.Background()); err == nil {
		t.Fatal("closed database query succeeded")
	}
}
