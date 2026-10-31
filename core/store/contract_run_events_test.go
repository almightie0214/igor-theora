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
		{"CheckStage", checkCheckStage},
		{"CheckRunReservation", checkCheckRunReservation},
		{"WikiRunReservation", checkWikiRunReservation},
		{"WikiQueue", checkWikiQueue},
		{"WikiNotes", checkWikiNotes},
		{"CheckRunAtomic", checkCheckRunAtomic},
		{"CheckQueue", checkCheckQueue},
		{"CheckNotes", checkCheckNotes},
		{"CheckOrder", checkCheckOrder},
		{"CheckCandidateReads", checkCheckCandidateReads},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkCheckRunReservation(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ref := graph.TaskRef{GoalID: CheckGoal, ID: CheckTask}
	if _, err := s.Task(ctx, ref); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("check task must be created lazily: %v", err)
	}
	addSeqGoal(t, s, seqGoal("g", "a"))
	goal, goalErr := s.GoalBySeq(ctx, 4)
	task, taskErr := s.TaskBySeq(ctx, 4)
	if goalErr != nil || taskErr != nil || goal.ID != "g" || task.GoalID != "g" {
		t.Fatalf("first human numbers changed: %+v %+v %v %v", goal, task, goalErr, taskErr)
	}
	checkCheckRunRepeated(t, s)
	addSeqGoal(t, s, seqGoal("h", "b"))
	goal, goalErr = s.GoalBySeq(ctx, 6)
	task, taskErr = s.TaskBySeq(ctx, 6)
	if goalErr != nil || taskErr != nil || goal.ID != "h" || task.GoalID != "h" {
		t.Fatalf("repeated reservation consumed numbers: %+v %+v %v %v", goal, task, goalErr, taskErr)
	}
}

func checkCheckRunRepeated(t *testing.T, s *Store) {
	ctx := context.Background()
	ref := graph.TaskRef{GoalID: CheckGoal, ID: CheckTask}
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	var previous int64
	for range 2 {
		id, err := s.StartCheckRun(ctx, Run{StartedAt: at, Worktree: "check-tree", BaseCommit: "main-head"})
		if err != nil {
			t.Fatal(err)
		}
		run, err := s.LastRun(ctx, ref, "check")
		want := Run{ID: id, GoalID: CheckGoal, TaskID: CheckTask, Stage: "check", Status: "running", StartedAt: at, Worktree: "check-tree", BaseCommit: "main-head"}
		if err != nil || id <= previous || !reflect.DeepEqual(run, want) {
			t.Fatalf("check run: %+v %v; want %+v", run, err, want)
		}
		previous = id
	}
	task, err := s.Task(ctx, ref)
	if err != nil || task.Seq != 5 || task.Status != graph.Blocked || !strings.HasPrefix(task.BlockedReason, "closed:") {
		t.Fatalf("reserved task: %+v %v", task, err)
	}
	goals, err := s.Goals(ctx)
	if err != nil || len(goals) != 1 || goals[0].ID != "g" {
		t.Fatalf("reserved goal visible: %+v %v", goals, err)
	}
}

func checkCheckRunAtomic(t *testing.T) {
	for _, stage := range []string{"check", "wiki"} {
		t.Run(stage, func(t *testing.T) { checkSideRunAtomic(t, stage) })
	}
}

func checkSideRunAtomic(t *testing.T, stage string) {
	for _, table := range []string{"goals", "tasks", "runs"} {
		t.Run(table, func(t *testing.T) {
			s := newStore(t)
			ctx := context.Background()
			before := seqState(t, s)
			if _, err := s.db.Exec(fmt.Sprintf(`CREATE TRIGGER reject_check BEFORE INSERT ON %s BEGIN SELECT RAISE(ABORT,'injected check failure'); END`, table)); err != nil {
				t.Fatal(err)
			}
			start := s.StartCheckRun
			if stage == "wiki" {
				start = s.StartWikiRun
			}
			if id, err := start(ctx, Run{StartedAt: time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)}); err == nil || id != 0 {
				t.Fatalf("failed check run accepted: %d %v", id, err)
			}
			if after := seqState(t, s); after != before {
				t.Fatalf("partial reservation remains: %s; before %s", after, before)
			}
			var runs int
			if err := s.db.QueryRow("SELECT COUNT(*) FROM runs").Scan(&runs); err != nil || runs != 0 {
				t.Fatalf("partial run remains: %d %v", runs, err)
			}
		})
	}
}

func checkCheckStage(t *testing.T) {
	for _, stage := range []string{"check", "wiki"} {
		t.Run(stage, func(t *testing.T) { checkSideStage(t, stage) })
	}
}

func checkSideStage(t *testing.T, stage string) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: stage, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.LastRun(ctx, ref, stage)
	if err != nil || run.ID != id || run.Attempt != 0 || run.Stage != stage {
		t.Fatalf("check run: %+v %v", run, err)
	}
	latest, err := s.LatestTaskRuns(ctx)
	if err != nil || len(latest) != 0 {
		t.Fatalf("ancillary check replaced Task stage: %+v %v", latest, err)
	}
	if err := s.FinishRun(ctx, id, "failed", graph.InternalError, "{}", Usage{}, at); err != nil {
		t.Fatal(err)
	}
	metrics, err := s.RetroMetrics(ctx, at, at.Add(time.Hour), nil)
	if err != nil || metrics.Values["aux_failed@"+stage].Value != 1 {
		t.Fatalf("check failure missing from ancillary metrics: %+v %v", metrics, err)
	}
}

func checkCheckNotes(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	id := actionRun(t, s, ref, "merge", "")
	for range 2 {
		if err := s.RequestCheck(ctx, id, ref.GoalID, at); err != nil {
			t.Fatal(err)
		}
	}
	events, err := s.Events(ctx, id)
	if err != nil || len(events) != 1 || events[0].Payload != `{"landing_check_request":"g"}` {
		t.Fatalf("request notes: %+v %v", events, err)
	}
	for _, want := range []bool{false, true} {
		if want {
			if err := s.AppendEvent(ctx, id, "note", `{"fix_goal":"g"}`, at); err != nil {
				t.Fatal(err)
			}
		}
		got, err := s.IsCheckFix(ctx, "g")
		if err != nil || got != want {
			t.Fatalf("fix = %v, %v; want %v", got, err, want)
		}
	}
}

func checkCheckQueue(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		failures     []graph.Failure
		want         int
	}{
		{"unfinished", "ready", nil, 0},
		{"closed", "blocked", nil, 0},
		{"done", "done", nil, 1},
		{"one_failure", "done", []graph.Failure{graph.InternalError}, 1},
		{"two_failures", "done", []graph.Failure{graph.InternalError, graph.ProviderUnavailable}, 0},
		{"interrupted_status", "done", []graph.Failure{graph.Interrupted, graph.InternalError}, 1},
		{"interrupted_failure", "done", []graph.Failure{graph.Interrupted, graph.InternalError}, 1},
		{"succeeded", "done", []graph.Failure{""}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			ref := addTasks(t, s)
			ctx := context.Background()
			at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
			id := actionRun(t, s, ref, "merge", "")
			if err := s.RequestCheck(ctx, id, "g", at); err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec("UPDATE tasks SET status=?,blocked_reason='closed' WHERE goal_id='g'", tc.status); err != nil {
				t.Fatal(err)
			}
			events, err := s.Events(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			for _, failure := range tc.failures {
				checkID, err := s.StartRun(ctx, Run{GoalID: "g", TaskID: "a", Stage: "check", StartedAt: at})
				if err != nil {
					t.Fatal(err)
				}
				if err := s.AppendEvent(ctx, checkID, "note", fmt.Sprintf(`{"landing_check":"g","request":%d}`, events[0].Seq), at); err != nil {
					t.Fatal(err)
				}
				status := "failed"
				if failure == "" {
					status = "succeeded"
				}
				if failure == graph.Interrupted && tc.name == "interrupted_status" {
					status = "interrupted"
				}
				if err := s.FinishRun(ctx, checkID, status, failure, "{}", Usage{}, at); err != nil {
					t.Fatal(err)
				}
			}
			got, err := s.PendingChecks(ctx)
			if err != nil || len(got) != tc.want {
				t.Fatalf("pending: %+v %v; want %d", got, err, tc.want)
			}
			if len(got) > 0 && got[0] != (CheckRequest{Seq: events[0].Seq, RunID: id, GoalID: "g"}) {
				t.Fatalf("request identity: %+v", got)
			}
		})
	}
}

func checkCheckOrder(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	ids := make(map[string]int64)
	for _, goal := range []string{"a", "z"} {
		if err := s.AddGoal(ctx, graph.Goal{ID: goal, Title: goal, Spec: "Check order"}, []graph.Task{{GoalID: goal, ID: "task", Title: "Task", Spec: "Check order", Status: graph.Pending}}, nil); err != nil {
			t.Fatal(err)
		}
		ids[goal] = actionRun(t, s, graph.TaskRef{GoalID: goal, ID: "task"}, "merge", "")
	}
	for i, goal := range []string{"z", "a"} {
		if err := s.RequestCheck(ctx, ids[goal], goal, at.Add(-time.Duration(i)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec("UPDATE tasks SET status='done' WHERE goal_id IN ('a','z')"); err != nil {
		t.Fatal(err)
	}
	got, err := s.PendingChecks(ctx)
	if err != nil || len(got) != 2 || got[0].GoalID != "z" || got[1].GoalID != "a" || got[0].Seq >= got[1].Seq {
		t.Fatalf("request order must use event seq: %+v %v", got, err)
	}
}

func checkCheckCandidateReads(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	id := actionRun(t, s, ref, "merge", "")
	if _, err := s.db.Exec(`UPDATE tasks SET status='done' WHERE goal_id='g'`); err != nil {
		t.Fatal(err)
	}
	appendNoticeInputs(t, s, id, at, `{}`, `{"landing_check_request":null}`, `{"landing_check_request":42}`, `{"landing_check_request":[]}`, `{"landing_check_request":{}}`, ` { "landing_check_\u0072equest" : "g" } `)
	if err := s.RequestCheck(ctx, id, "g", at); err != nil {
		t.Fatal(err)
	}
	pending, err := s.PendingChecks(ctx)
	if err != nil || len(pending) != 1 || pending[0].GoalID != "g" {
		t.Fatalf("escaped request and invalid types: %+v %v", pending, err)
	}
	request := pending[0]
	checkID := actionRun(t, s, ref, "check", graph.InternalError)
	for range 2 {
		if err := s.AppendEvent(ctx, checkID, "note", fmt.Sprintf(` { "landing_\u0063heck":"g", "request":%d } `, request.Seq), at); err != nil {
			t.Fatal(err)
		}
	}
	for _, size := range []int{0, 512} {
		if _, err := s.db.Exec(`WITH RECURSIVE n(x) AS (SELECT 1 WHERE ?>0 UNION ALL SELECT x+1 FROM n WHERE x<?)
		 INSERT INTO events(run_id,at,kind,payload) SELECT ?,?,'note',json_object('text',hex(zeroblob(2048))) FROM n`, size, size, checkID, timestamp(at)); err != nil {
			t.Fatal(err)
		}
		got, err := s.PendingChecks(ctx)
		if err != nil || !reflect.DeepEqual(got, []CheckRequest{request}) {
			t.Fatalf("duplicate failure notes or unrelated history changed pending: %+v %v", got, err)
		}
	}
	checkNoticePlan(t, s, pendingChecksSQL, "events_check_requests", "events_check_results")
	if _, err := s.db.Exec(`DROP INDEX events_check_requests; DROP INDEX events_check_results`); err != nil {
		t.Fatal(err)
	}
	if got, err := s.PendingChecks(ctx); err != nil || !reflect.DeepEqual(got, []CheckRequest{request}) {
		t.Fatalf("schema without optional indexes changed result: %+v %v", got, err)
	}
}

func appendNoticeInputs(t *testing.T, s *Store, run int64, at time.Time, payloads ...string) {
	// Invalid historical bytes are constructed outside INSERT-time usage aggregation.
	if _, err := s.db.Exec(`INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note','{}'); UPDATE events SET payload='bad' WHERE seq=last_insert_rowid()`, run, timestamp(at)); err != nil {
		t.Fatal(err)
	}
	for _, payload := range payloads {
		if err := s.AppendEvent(context.Background(), run, "note", payload, at); err != nil {
			t.Fatal(err)
		}
	}
}

func checkNoticePlan(t *testing.T, s *Store, query string, indexes ...string) {
	if _, err := s.db.Exec(`ANALYZE`); err != nil {
		t.Fatal(err)
	}
	rows, err := s.db.Query("EXPLAIN QUERY PLAN " + query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(&plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	t.Log(plan.String())
	for _, index := range indexes {
		if !strings.Contains(plan.String(), index) {
			t.Errorf("candidate index %s missing from plan", index)
		}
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
		stage   string
	}{
		{"succeeded", "", "gate"}, {"interrupted", graph.Interrupted, "gate"}, {"failed", graph.ProviderUnavailable, "gate"}, {"failed", graph.CompactionFailed, "gate"}, {"failed", graph.ConflictUnresolved, "gate"},
		{"interrupted", graph.Interrupted, "maestro"},
	} {
		want := Run{GoalID: "g", TaskID: "a", Attempt: 1, Round: 1, Stage: ending.stage, StartedAt: at, Worktree: "tree", BaseCommit: "base", CandidateCommit: "candidate", MergedCommit: "merged"}
		id, err := s.StartRun(ctx, want)
		if err != nil {
			t.Fatal(err)
		}
		want.ID, want.Status, want.Failure = id, ending.status, ending.failure
		want.FinishedAt, want.Result, want.Usage = at.Add(time.Minute), `{"exit":0}`, Usage{Input: 12, Output: 7, CachedInput: 5}
		if err := s.FinishRun(ctx, id, want.Status, want.Failure, want.Result, want.Usage, want.FinishedAt); err != nil {
			t.Fatal(err)
		}
		got, err := s.LastRun(ctx, ref, ending.stage)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("run = %+v, %v; want %+v", got, err, want)
		}
		if err := s.FinishRun(ctx, id, "failed", graph.GateFailed, "changed", Usage{}, at); !errors.Is(err, ErrRunAlreadyFinished) {
			t.Fatalf("closed run rewritten: %v", err)
		}
		got, err = s.LastRun(ctx, ref, ending.stage)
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
		{"running", "", Usage{}}, {"failed", "unknown", Usage{}}, {"failed", "needs_input", Usage{}}, {"succeeded", graph.GateFailed, Usage{}}, {"succeeded", graph.ConflictUnresolved, Usage{}},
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
