package store

import (
	"context"
	"encoding/json"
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
		{"CurateReads", checkCurateReads},
		{"RunAndEventRejections", checkRunAndEventRejections},
		{"EventsAreAppendOnly", checkEventsAreAppendOnly},
		{"CheckStage", checkCheckStage},
		{"CheckRunReservation", checkCheckRunReservation},
		{"WikiRunReservation", checkWikiRunReservation},
		{"WikiQueue", checkWikiQueue},
		{"WikiRequests", checkWikiRequests},
		{"WikiStateErrors", checkWikiStateErrors},
		{"CheckRunAtomic", checkCheckRunAtomic},
		{"CheckQueue", checkCheckQueue},
		{"CheckNotes", checkCheckNotes},
		{"CheckOrder", checkCheckOrder},
		{"CheckCandidateReads", checkCheckCandidateReads},
		{"CheckCancelSelection", checkCheckCancelSelection},
		{"StoppedCheckLogProjection", checkStoppedCheckLogProjection},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkCheckRunReservation(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ref := graph.TaskRef{GoalID: CheckGoal, ID: CheckTask}
	task, err := s.Task(ctx, ref)
	if err != nil || task.Seq != -4 || task.Status != graph.Blocked || !strings.HasPrefix(task.BlockedReason, "closed:") {
		t.Fatalf("check task must be seeded with negative seq: %+v %v", task, err)
	}
	addSeqGoal(t, s, seqGoal("g", "a"))
	goal, goalErr := s.GoalBySeq(ctx, 1)
	task, taskErr := s.TaskBySeq(ctx, 1)
	if goalErr != nil || taskErr != nil || goal.ID != "G-1" || task.GoalID != "G-1" {
		t.Fatalf("first human numbers changed: %+v %+v %v %v", goal, task, goalErr, taskErr)
	}
	checkCheckRunRepeated(t, s)
	addSeqGoal(t, s, seqGoal("h", "b"))
	goal, goalErr = s.GoalBySeq(ctx, 2)
	task, taskErr = s.TaskBySeq(ctx, 2)
	if goalErr != nil || taskErr != nil || goal.ID != "G-2" || task.GoalID != "G-2" {
		t.Fatalf("repeated check runs consumed numbers: %+v %+v %v %v", goal, task, goalErr, taskErr)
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
	if err != nil || task.Seq != -4 || task.Status != graph.Blocked || !strings.HasPrefix(task.BlockedReason, "closed:") {
		t.Fatalf("reserved task: %+v %v", task, err)
	}
	goals, err := s.Goals(ctx)
	if err != nil || len(goals) != 1 || goals[0].ID != "G-1" {
		t.Fatalf("reserved goal visible: %+v %v", goals, err)
	}
}

func checkCheckRunAtomic(t *testing.T) {
	for _, stage := range []string{"check", "wiki"} {
		t.Run(stage, func(t *testing.T) { checkSideRunAtomic(t, stage) })
	}
}

func checkSideRunAtomic(t *testing.T, stage string) {
	s := newStore(t)
	ctx := context.Background()
	before := seqState(t, s)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_check BEFORE INSERT ON runs BEGIN SELECT RAISE(ABORT,'injected check failure'); END`); err != nil {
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
	if err := s.FinishRun(ctx, id, "failed", graph.InternalError, "{}", at); err != nil {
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
	if err != nil || len(events) != 1 || events[0].Payload != `{"landing_check_request":"G-1"}` {
		t.Fatalf("request notes: %+v %v", events, err)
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
			if err := s.RequestCheck(ctx, id, ref.GoalID, at); err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec("UPDATE tasks SET status=?,blocked_reason='closed' WHERE goal_id=?", tc.status, ref.GoalID); err != nil {
				t.Fatal(err)
			}
			events, err := s.Events(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			for _, failure := range tc.failures {
				checkID, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "check", StartedAt: at})
				if err != nil {
					t.Fatal(err)
				}
				if err := s.AppendEvent(ctx, checkID, "note", fmt.Sprintf(`{"landing_check":"%s","request":%d}`, ref.GoalID, events[0].Seq), at); err != nil {
					t.Fatal(err)
				}
				status := "failed"
				if failure == "" {
					status = "succeeded"
				}
				if failure == graph.Interrupted && tc.name == "interrupted_status" {
					status = "interrupted"
				}
				if err := s.FinishRun(ctx, checkID, status, failure, "{}", at); err != nil {
					t.Fatal(err)
				}
			}
			got, err := s.PendingChecks(ctx)
			if err != nil || len(got) != tc.want {
				t.Fatalf("pending: %+v %v; want %d", got, err, tc.want)
			}
			if len(got) > 0 && got[0] != (CheckRequest{Seq: events[0].Seq, RunID: id, GoalID: ref.GoalID}) {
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
	var goals []string
	for _, title := range []string{"a", "z"} {
		created, assigned, err := s.RegisterGoal(ctx, graph.Goal{Title: title, Spec: "Check order"}, []graph.Task{{Title: "Task", Spec: "Check order", Status: graph.Pending}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		goals = append(goals, created.ID)
		ids[created.ID] = actionRun(t, s, graph.TaskRef{GoalID: created.ID, ID: assigned[0].ID}, "merge", "")
	}
	for i, goal := range []string{goals[1], goals[0]} {
		if err := s.RequestCheck(ctx, ids[goal], goal, at.Add(-time.Duration(i)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec("UPDATE tasks SET status='done' WHERE goal_id IN (?,?)", goals[0], goals[1]); err != nil {
		t.Fatal(err)
	}
	got, err := s.PendingChecks(ctx)
	if err != nil || len(got) != 2 || got[0].GoalID != goals[1] || got[1].GoalID != goals[0] || got[0].Seq >= got[1].Seq {
		t.Fatalf("request order must use event seq: %+v %v", got, err)
	}
}

func checkCheckCandidateReads(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	id := actionRun(t, s, ref, "merge", "")
	if _, err := s.db.Exec(`UPDATE tasks SET status='done' WHERE goal_id='G-1'`); err != nil {
		t.Fatal(err)
	}
	appendNoticeInputs(t, s, id, at, `{}`, `{"landing_check_request":null}`, `{"landing_check_request":42}`, `{"landing_check_request":[]}`, `{"landing_check_request":{}}`, ` { "landing_check_\u0072equest" : "G-1" } `)
	if err := s.RequestCheck(ctx, id, "G-1", at); err != nil {
		t.Fatal(err)
	}
	pending, err := s.PendingChecks(ctx)
	if err != nil || len(pending) != 1 || pending[0].GoalID != "G-1" {
		t.Fatalf("escaped request and invalid types: %+v %v", pending, err)
	}
	request := pending[0]
	checkID := actionRun(t, s, ref, "check", graph.InternalError)
	for range 2 {
		if err := s.AppendEvent(ctx, checkID, "note", fmt.Sprintf(` { "landing_\u0063heck":"G-1", "request":%d } `, request.Seq), at); err != nil {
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

func checkCheckCancelSelection(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	reqSeq := seedDoneCheckGoal(t, s)
	if err := s.CheckExecution(ctx, ExecutionRequest{Scope: "goal", Action: "stop", Target: "G-2"}); !errors.Is(err, ErrExecutionTargetEnded) {
		t.Fatalf("done goal without check: %v", err)
	}
	if err := s.CheckExecution(ctx, ExecutionRequest{Scope: "goal", Action: "start", Target: "G-1"}); !errors.Is(err, ErrExecutionTargetEnded) {
		t.Fatalf("start done goal with check: %v", err)
	}
	if err := s.CheckExecution(ctx, ExecutionRequest{Scope: "goal", Action: "stop", Target: "G-1"}); err != nil {
		t.Fatalf("check stop done goal with check: %v", err)
	}
	assertCheckCancelled(t, s, reqSeq, false)
	checkCancelRollback(t, s, reqSeq)
	gen, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "goal", Action: "stop", Target: "G-1"})
	if err != nil || gen != 1 {
		t.Fatalf("select cancel = %d, %v", gen, err)
	}
	assertCheckCancelled(t, s, reqSeq, true)
	if pending, err := s.PendingChecks(ctx); err != nil || len(pending) != 0 {
		t.Fatalf("cancelled check remained pending: %+v %v", pending, err)
	}
	if _, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "goal", Action: "stop", Target: "G-1", ExpectedGeneration: gen}); !errors.Is(err, ErrExecutionTargetEnded) {
		t.Fatalf("repeat cancel = %v, want ErrExecutionTargetEnded", err)
	}
}

func seedDoneCheckGoal(t *testing.T, s *Store) int64 {
	t.Helper()
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	if err := s.AddGoal(ctx, graph.Goal{Title: "plain", Spec: "no check"}, []graph.Task{{Title: "a", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE tasks SET status='done',merged_commit='m' WHERE goal_id IN ('G-1','G-2')`); err != nil {
		t.Fatal(err)
	}
	id := actionRun(t, s, ref, "merge", "")
	if err := s.RequestCheck(ctx, id, "G-1", at); err != nil {
		t.Fatal(err)
	}
	pending, err := s.PendingChecks(ctx)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
	return pending[0].Seq
}

func checkCancelRollback(t *testing.T, s *Store, reqSeq int64) {
	t.Helper()
	if _, err := s.db.Exec(`CREATE TRIGGER reject_cancel_gen BEFORE UPDATE OF command_generation ON run_control BEGIN SELECT RAISE(ABORT,'cancel rollback'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SelectExecution(context.Background(), ExecutionRequest{Scope: "goal", Action: "stop", Target: "G-1"}); err == nil {
		t.Fatal("trigger did not roll back check cancel")
	}
	assertCheckCancelled(t, s, reqSeq, false)
	if _, err := s.db.Exec(`DROP TRIGGER reject_cancel_gen`); err != nil {
		t.Fatal(err)
	}
}

func assertCheckCancelled(t *testing.T, s *Store, reqSeq int64, want bool) {
	t.Helper()
	if cancelled, err := s.CheckCancelled(context.Background(), reqSeq); err != nil || cancelled != want {
		t.Fatalf("CheckCancelled(%d) = %t, %v; want %t", reqSeq, cancelled, err, want)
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

func checkCurateReads(t *testing.T) {
	for _, count := range []int{1, 10} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			s, path := newExecutionStore(t)
			ctx, at := t.Context(), time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
			var want []CurateRun
			var running []Run
			for range count {
				goal, ids := addExecutionGoal(t, s, 1)
				for _, row := range []struct{ stage, status, note string }{
					{"curate", "succeeded", `{"material":"reviewer","through":12}`},
					{"curate", "running", `{"through":7}`},
					{"curate", "failed", ""},
					{"implement", "running", ""},
				} {
					run := seedCurateRun(t, s, goal, ids[0], row.stage, row.status, row.note, at)
					if row.stage == "curate" {
						want = append([]CurateRun{{ID: run.ID, Status: row.status, Note: row.note}}, want...)
						if row.status == "running" {
							running = append(running, run)
						}
					}
				}
			}
			if _, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "curate", StartedAt: at}); err != nil {
				t.Fatal(err)
			}
			statements := wrapWriterWait(t, s, path, nil, nil)
			*statements = 0
			history, err := s.CurateHistory(ctx)
			if err != nil || *statements != 1 || !reflect.DeepEqual(history, want) {
				t.Fatalf("CurateHistory statements=%d: %+v %v; want %+v", *statements, history, err, want)
			}
			*statements = 0
			runs, err := s.RunningStageRuns(ctx, "curate")
			if err != nil || *statements != 1 || !reflect.DeepEqual(runs, running) {
				t.Fatalf("RunningStageRuns statements=%d: %+v %v; want %+v", *statements, runs, err, running)
			}
		})
	}
}

func seedCurateRun(t *testing.T, s *Store, goal, taskID, stage, status, note string, at time.Time) Run {
	t.Helper()
	ctx := t.Context()
	run := Run{GoalID: goal, TaskID: taskID, Attempt: 1, Round: 2, Stage: stage, StartedAt: at, Worktree: "tree", BaseCommit: "base", CandidateCommit: "candidate"}
	id, err := s.StartRun(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	run.ID, run.Status = id, status
	var payloads []string
	if note != "" {
		payloads = []string{`{"operator_action":{"action":"stop"}}`, `{"material":42}`, `{"through":"wrong"}`, note, `{"material":"later","through":99}`}
	}
	for _, payload := range payloads {
		if err := s.AppendEvent(ctx, id, "note", payload, at); err != nil {
			t.Fatal(err)
		}
	}
	if status != "running" {
		failure := graph.Failure("")
		if status == "failed" {
			failure = graph.InternalError
		}
		if err := s.FinishRun(ctx, id, status, failure, "result", at.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	return run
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
		{"succeeded", "", "gate"}, {"interrupted", graph.Interrupted, "gate"}, {"failed", graph.ProviderUnavailable, "gate"}, {"failed", graph.CompactionFailed, "gate"}, {"failed", graph.ConflictUnresolved, "gate"}, {"failed", graph.StoppedCheck, "gate"}, {"failed", graph.StoppedCheck, "review"}, {"failed", graph.StoppedCheck, "merge"},
	} {
		want := Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: ending.stage, StartedAt: at, Worktree: "tree", BaseCommit: "base", CandidateCommit: "candidate", MergedCommit: "merged"}
		id, err := s.StartRun(ctx, want)
		if err != nil {
			t.Fatal(err)
		}
		want.ID, want.Status, want.Failure = id, ending.status, ending.failure
		want.FinishedAt, want.Result = at.Add(time.Minute), `{"exit":0}`
		if err := s.FinishRun(ctx, id, want.Status, want.Failure, want.Result, want.FinishedAt); err != nil {
			t.Fatal(err)
		}
		got, err := s.LastRun(ctx, ref, ending.stage)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("run = %+v, %v; want %+v", got, err, want)
		}
		if err := s.FinishRun(ctx, id, "failed", graph.GateFailed, "changed", at); !errors.Is(err, ErrRunAlreadyFinished) {
			t.Fatalf("closed run rewritten: %v", err)
		}
		got, err = s.LastRun(ctx, ref, ending.stage)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("repeated finish changed evidence: %+v, %v; want %+v", got, err, want)
		}
	}
	if err := s.FinishRun(ctx, 999, "succeeded", "", "{}", at); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("missing run finish: %v", err)
	}
}

func checkStoppedCheckLogProjection(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	gateResult := `{"passed":false,"stopped":{"commands":[{"argv":["go","test"],"seconds":12}]},"output":"SECRET"}`
	otherResult := `{"stopped":{"commands":[{"argv":["go","test"],"seconds":9}]},"output":"SECRET"}`
	gateFail := `{"passed":false,"output":"SECRET"}`
	cases := []struct {
		stage   string
		failure graph.Failure
		result  string
		wantStp bool
	}{
		{"gate", graph.StoppedCheck, gateResult, true},
		{"review", graph.StoppedCheck, otherResult, true},
		{"merge", graph.StoppedCheck, otherResult, true},
		{"gate", graph.GateFailed, gateFail, false},
	}
	for _, tc := range cases {
		id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: tc.stage, StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(ctx, id, "failed", tc.failure, tc.result, at.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	assertProjected := func(label string, runs []Run) {
		if len(runs) != len(cases) {
			t.Fatalf("%s: len=%d want %d", label, len(runs), len(cases))
		}
		for i, run := range runs {
			tc := cases[i]
			if run.Failure != tc.failure || strings.Contains(run.Result, "SECRET") {
				t.Fatalf("%s[%d]: failure=%q result=%s", label, i, run.Failure, run.Result)
			}
			if !tc.wantStp {
				if run.Result != "" {
					t.Fatalf("%s[%d]: non-stopped result=%q want empty", label, i, run.Result)
				}
				continue
			}
			var decoded struct {
				Stopped *struct {
					Commands []struct {
						Argv []string `json:"argv"`
					} `json:"commands"`
				} `json:"stopped"`
			}
			if err := json.Unmarshal([]byte(run.Result), &decoded); err != nil {
				t.Fatalf("%s[%d]: decode %s: %v", label, i, run.Result, err)
			}
			if decoded.Stopped == nil || len(decoded.Stopped.Commands) != 1 {
				t.Fatalf("%s[%d]: decoded=%+v raw=%s", label, i, decoded, run.Result)
			}
		}
	}
	logRows, err := s.TaskLog(ctx, ref, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	logRuns := make([]Run, len(logRows))
	for i, row := range logRows {
		logRuns[i] = row.Run
	}
	assertProjected("TaskLog", logRuns)
	screenRuns, err := s.ScreenRuns(ctx, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	assertProjected("ScreenRuns", screenRuns)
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
	}{
		{"running", ""}, {"failed", "unknown"}, {"failed", "needs_input"}, {"succeeded", graph.GateFailed}, {"succeeded", graph.ConflictUnresolved},
		{"interrupted", ""},
	} {
		if err := s.FinishRun(ctx, id, test.status, test.failure, "{}", time.Now()); err == nil {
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
