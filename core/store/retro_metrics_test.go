package store

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func retroAt(minutes int) time.Time {
	return time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC).Add(time.Duration(minutes) * time.Minute)
}

func retroTaskRow(t *testing.T, s *Store, goal, id, status string, seq int, touches string) {
	if _, err := s.db.Exec(`INSERT INTO goals(id,title,spec,created_at) VALUES(?,?,?,?) ON CONFLICT(id) DO NOTHING`, goal, goal, "spec", timestamp(retroAt(-3000))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO tasks(goal_id,id,title,spec,status,seq,created_at,updated_at,touches) VALUES(?,?,?,?,?,?,?,?,?)`, goal, id, id, "spec", status, seq+100, timestamp(retroAt(0)), timestamp(retroAt(0)), touches); err != nil {
		t.Fatal(err)
	}
}

func retroRunRow(t *testing.T, s *Store, r Run) int64 {
	if r.StartedAt.IsZero() {
		r.StartedAt = retroAt(0)
	}
	if r.Status == "" {
		r.Status = "succeeded"
	}
	var finished any
	if !r.FinishedAt.IsZero() {
		finished = timestamp(r.FinishedAt)
	} else if r.Status != "running" {
		finished = timestamp(r.StartedAt)
	}
	res, err := s.db.Exec(`INSERT INTO runs(goal_id,task_id,stage,attempt,round,status,failure,started_at,finished_at,base_commit,candidate_commit,result,input_tokens,output_tokens,cached_input_tokens) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, r.GoalID, r.TaskID, r.Stage, r.Attempt, r.Round, r.Status, string(r.Failure), timestamp(r.StartedAt), finished, r.BaseCommit, r.CandidateCommit, r.Result, r.Usage.Input, r.Usage.Output, r.Usage.CachedInput)
	if err != nil {
		t.Fatal(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func retroRead(t *testing.T, s *Store, shared ...string) Metrics {
	m, err := s.RetroMetrics(context.Background(), retroAt(0), retroAt(600), shared)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func retroValue(t *testing.T, m Metrics, key string, want float64) {
	got, ok := m.Values[key]
	if !ok || got.Value != want {
		t.Errorf("%s = %+v (present %v), want %v", key, got, ok, want)
	}
}

func retroIDs(t *testing.T, m Metrics, key string, want ...int64) {
	got, ok := m.Values[key]
	if !ok || !reflect.DeepEqual(got.Runs, append([]int64{}, want...)) {
		t.Errorf("%s runs = %v, want %v", key, got.Runs, want)
	}
}

func TestRetroTaskMetrics(t *testing.T) {
	t.Run("full history and review completion", func(t *testing.T) {
		s := newStore(t)
		retroTaskRow(t, s, "g", "work", "done", 1, `["core/"]`)
		retroTaskRow(t, s, "g", "review-only", "done", 2, `["docs/"]`)
		retroTaskRow(t, s, "g", "unfinished", "ready", 3, `["x"]`)
		retroTaskRow(t, s, "theora-custom", "t", "done", 4, `[]`)
		first := retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "implement", StartedAt: retroAt(-1440)})
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "implement", StartedAt: retroAt(0)})
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "review", Round: 1, Status: "failed", Failure: graph.ReviewRejected, Result: `{"findings":[{"reraises":1},{"reraises":0}]}`})
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "review", Round: 3, Result: `{"findings":[{"reraises":2}]}`})
		for _, failure := range []graph.Failure{graph.GateFailed, graph.MergedGateFailed} {
			retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "gate", Status: "failed", Failure: failure})
		}
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "merge", Status: "failed", Failure: graph.MergedGateFailed})
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "merge", FinishedAt: retroAt(60)})
		last := retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "merge", FinishedAt: retroAt(120)})
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "work", Stage: "goal_review", FinishedAt: retroAt(300)})
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "review-only", Stage: "prepare"})
		retroRunRow(t, s, Run{GoalID: "g", TaskID: "review-only", Stage: "goal_review", FinishedAt: retroAt(180)})
		for _, goal := range []string{"g", "theora-custom"} {
			task := "unfinished"
			if goal != "g" {
				task = "t"
			}
			retroRunRow(t, s, Run{GoalID: goal, TaskID: task, Stage: "merge", FinishedAt: retroAt(60)})
		}
		m := retroRead(t, s)
		for key, want := range map[string]float64{"tasks_done": 2, "task_wall_h@g/work": 26, "task_wall_h@g/review-only": 3, "task_wall_h.p50": 14.5, "task_wall_h.max": 26, "implement_runs@g/work": 2, "gate_failed@g/work": 2, "review_rejected@g/work": 1, "review_rounds@g/work": 3, "review_rounds.p50": 3, "reraises@g/work": 2} {
			retroValue(t, m, key, want)
		}
		retroIDs(t, m, "task_wall_h@g/work", first, last)
		if _, ok := m.Values["task_wall_h@g/unfinished"]; ok {
			t.Fatal("unfinished task counted")
		}
	})
	t.Run("top ten and evidence cap", func(t *testing.T) {
		s := newStore(t)
		for i := 0; i < 12; i++ {
			id := fmt.Sprintf("t%02d", i)
			retroTaskRow(t, s, "g", id, "done", i+1, `["x"]`)
			for j := 0; j < 25; j++ {
				retroRunRow(t, s, Run{GoalID: "g", TaskID: id, Stage: "implement", StartedAt: retroAt(-60)})
			}
			retroRunRow(t, s, Run{GoalID: "g", TaskID: id, Stage: "merge", FinishedAt: retroAt(60)})
		}
		m := retroRead(t, s)
		retroValue(t, m, "tasks_done", 12)
		retroValue(t, m, "task_wall_h.p50", 2)
		for i := 0; i < 12; i++ {
			key := fmt.Sprintf("task_wall_h@g/t%02d", i)
			_, ok := m.Values[key]
			if ok != (i < 10) {
				t.Errorf("top ten: %s present=%v", key, ok)
			}
		}
		ids := m.Values["implement_runs@g/t00"].Runs
		if len(ids) != 20 || ids[0] != 1 || ids[19] != 20 {
			t.Fatalf("evidence cap/order: %v", ids)
		}
	})
}

func TestRetroReadyWait(t *testing.T) {
	s := newStore(t)
	retroTaskRow(t, s, "dep", "review", "done", 1, `["dep/"]`)
	retroTaskRow(t, s, "g", "t", "ready", 2, `["core/", "docs/a.md"]`)
	retroTaskRow(t, s, "busy", "code", "running", 3, `["CORE/file.go"]`)
	retroTaskRow(t, s, "busy", "shared", "running", 4, `["docs/a.md"]`)
	if _, err := s.db.Exec(`INSERT INTO task_edges(goal_id,to_task,from_goal,from_task) VALUES('g','t','dep','review')`); err != nil {
		t.Fatal(err)
	}
	retroRunRow(t, s, Run{GoalID: "dep", TaskID: "review", Stage: "goal_review", StartedAt: retroAt(-60), FinishedAt: retroAt(30)})
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "prepare", StartedAt: retroAt(90)})
	busy := retroRunRow(t, s, Run{GoalID: "busy", TaskID: "code", Stage: "implement", StartedAt: retroAt(20), FinishedAt: retroAt(30)})
	open := retroRunRow(t, s, Run{GoalID: "busy", TaskID: "code", Stage: "implement", StartedAt: retroAt(90), Status: "running"})
	retroRunRow(t, s, Run{GoalID: "busy", TaskID: "code", Stage: "implement", StartedAt: retroAt(-60), FinishedAt: retroAt(29)})
	retroRunRow(t, s, Run{GoalID: "busy", TaskID: "code", Stage: "implement", StartedAt: retroAt(91), Status: "running"})
	retroRunRow(t, s, Run{GoalID: "busy", TaskID: "shared", Stage: "implement", StartedAt: retroAt(20), Status: "running"})
	m := retroRead(t, s, "docs/")
	retroValue(t, m, "ready_wait_min@g/t", 60)
	retroValue(t, m, "ready_wait_min.p50", 60)
	retroValue(t, m, "ready_wait_min.max", 60)
	retroIDs(t, m, "ready_wait_min@g/t", busy, open)
}

func TestRetroWaitEpisodes(t *testing.T) {
	for _, tc := range []struct {
		name, note          string
		human, parent, open bool
	}{
		{name: "answer", note: `{"operator_answer":{"by":"human"}}`, human: true},
		{name: "retry", note: `{"operator_action":{"by":"human","action":"retry"}}`, human: true},
		{name: "budget", note: `{"budget_grant":{"by":"human"}}`, human: true},
		{name: "lines", note: `{"line_grant":{"by":"human"}}`, human: true},
		{name: "tell", note: `{"operator_message":{"by":"human"}}`},
		{name: "update", note: `{"operator_action":{"by":"human","action":"update_goal"}}`},
		{name: "maestro", note: `{"operator_answer":{"by":"maestro"}}`},
		{name: "parent", parent: true}, {name: "unfinished", open: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			retroTaskRow(t, s, "g", "t", "ready", 1, `["x"]`)
			if !tc.parent {
				retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "implement", StartedAt: retroAt(10), FinishedAt: retroAt(20), Status: "failed", Failure: graph.NeedsInput})
			}
			id := retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "maestro", StartedAt: retroAt(30), FinishedAt: retroAt(40), Result: `{"action":"escalate"}`})
			if tc.parent {
				if err := s.RecordMaestroTrigger(context.Background(), id, "parent", 0, retroAt(30)); err != nil {
					t.Fatal(err)
				}
			}
			if tc.note != "" {
				if err := s.AppendEvent(context.Background(), id, "note", tc.note, retroAt(50)); err != nil {
					t.Fatal(err)
				}
			}
			if !tc.open {
				retroRunRow(t, s, Run{GoalID: "g", TaskID: "t", Stage: "prepare", StartedAt: retroAt(80)})
			}
			m := retroRead(t, s)
			human, maestro, count := float64(0), float64(60), float64(0)
			if tc.human {
				human, maestro, count = 60, 0, 1
			}
			if tc.parent {
				maestro = 0
			}
			if tc.open {
				maestro = 580
			}
			retroValue(t, m, "human_waits", count)
			retroValue(t, m, "human_wait_min.sum", human)
			retroValue(t, m, "maestro_wait_min.sum", maestro)
			if tc.human {
				retroValue(t, m, "human_wait_min@g/t", 60)
			}
		})
	}
}
