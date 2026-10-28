package store

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func checkMaestroNoticeCandidates(t *testing.T) {
	// Historic rows can predate the JSON-reading INSERT triggers.
	s := runsStoreWithDefinition(t, filepath.Join(t.TempDir(), "notices.sqlite3"), "native", schema)
	ref, blocking := askedTask(t, s)
	id := endedMaestro(t, s, ref, "succeeded", "", `{"Action":"escalate","Reason":"historical"}`)
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	consult := endedMaestro(t, s, ref, "succeeded", "", `{"action":"reply","text":"not current"}`)
	for _, note := range []struct {
		run     int64
		payload string
	}{
		{consult, ` { "maestro_trigg\u0065r" : { "kind" : "consult" } } `},
		{blocking, fmt.Sprintf(`{"run_requ\u0065st":{"maestro_run":%d}}`, id)},
		{blocking, `{"maestr\u006f":"limit reached"}`},
		{blocking, `{"maestro":`},
		{blocking, `{"maestro":{},"run_request":[],"maestro_trigger":null}`},
	} {
		if err := s.AppendEvent(ctx, note.run, "note", note.payload, at); err != nil {
			t.Fatal(err)
		}
	}
	before, err := s.HumanMaestroNotices(ctx, ref.GoalID)
	if err != nil || len(before) != 1 || before[0].Action != "" || !before[0].Limit || before[0].RunID != id {
		t.Fatalf("notice=%+v err=%v", before, err)
	}
	for _, count := range []int{10, 3000} {
		if _, err := s.db.Exec(`WITH RECURSIVE n(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM n WHERE x<?)
		 INSERT INTO events(run_id,at,kind,payload) SELECT ?,?,'note',json_object('unrelated',printf('%02000d',x)) FROM n`, count, blocking, timestamp(at)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec("ANALYZE"); err != nil {
			t.Fatal(err)
		}
		got, err := s.HumanMaestroNotices(ctx, ref.GoalID)
		if err != nil || !reflect.DeepEqual(got, before) {
			t.Fatalf("after %d notes: %+v err=%v want=%+v", count, got, err, before)
		}
		checkMaestroCandidateSize(t, s)
		plan := maestroNoticePlan(t, s)
		t.Logf("unrelated=%d\n%s", count, plan)
		for _, boundary := range []string{"MATERIALIZE notices", "events_maestro_limit", "events_maestro_consult", "events_command_maestro"} {
			if !strings.Contains(plan, boundary) {
				t.Errorf("missing candidate boundary %s", boundary)
			}
		}
	}
}

func checkMaestroCandidateSize(t *testing.T, s *Store) {
	rows, err := s.db.Query("SELECT idx,stat FROM sqlite_stat1 WHERE idx IN ('events_maestro_limit','events_maestro_consult','events_command_maestro')")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var idx, stat string
		if err := rows.Scan(&idx, &stat); err != nil {
			t.Fatal(err)
		}
		if strings.Fields(stat)[0] != "1" {
			t.Errorf("%s candidates grew: %s", idx, stat)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func maestroNoticePlan(t *testing.T, s *Store) string {
	rows, err := s.db.Query("EXPLAIN QUERY PLAN "+maestroNoticesSQL, true, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}
