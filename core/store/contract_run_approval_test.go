package store

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestRunApproval(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"ApproveRunOnce", checkApproveRunOnce},
		{"ApproveRunConcurrentStores", checkApproveRunConcurrentStores},
		{"RecordRunResultAtomic", checkRecordRunResultAtomic},
		{"UndecidedRunRequests", checkUndecidedRunRequests},
		{"CurrentHandover", checkCurrentHandover},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkApproveRunOnce(t *testing.T) {
	ctx := context.Background()
	t.Run("approve and decide once", func(t *testing.T) {
		s := newStore(t)
		ref, _ := askedTask(t, s)
		request := addRunRequest(t, s, ref)
		if err := s.ApproveRun(ctx, ref, request.Seq, true, "human"); err != nil {
			t.Fatal(err)
		}
		for _, approve := range []bool{true, false} {
			before := goalUpdateSnapshot(t, s)
			if err := s.ApproveRun(ctx, ref, request.Seq, approve, "human"); !errors.Is(err, ErrRunRequestDecided) || before != goalUpdateSnapshot(t, s) {
				t.Fatalf("second approval=%v", err)
			}
		}
		checkActionNote(t, s, request.RunID, "run_approval", map[string]any{"request": float64(request.Seq), "approve": true, "by": "human"}, 2)
		pending, err := s.PendingRunRequests(ctx)
		if err != nil || len(pending) != 1 || pending[0].Seq != request.Seq || pending[0].Approval == nil || !*pending[0].Approval {
			t.Fatalf("pending=%+v err=%v", pending, err)
		}
	})
	t.Run("retry reuses a1", func(t *testing.T) {
		s := newStore(t)
		ref, old := askedTask(t, s)
		request := addRunRequest(t, s, ref)
		if err := s.Retry(ctx, ref, "human"); err != nil {
			t.Fatal(err)
		}
		assertRequestExpired(t, s, ref, request.Seq)
		moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		next := actionRun(t, s, ref, "implement", graph.NeedsInput)
		moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "Again?", MaxAttempts: 1})
		task, err := s.Task(ctx, ref)
		if err != nil || task.Attempt != 1 || next == old {
			t.Fatalf("retry task=%+v old=%d next=%d err=%v", task, old, next, err)
		}
		assertRequestExpired(t, s, ref, request.Seq)
		fresh := addRunRequest(t, s, ref)
		if err := s.ApproveRun(ctx, ref, fresh.Seq, true, "human"); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("goal closed", func(t *testing.T) {
		s := newStore(t)
		ref, _ := askedTask(t, s)
		request := addRunRequest(t, s, ref)
		if _, err := s.CloseGoal(ctx, ref.GoalID, "withdrawn", "human"); err != nil {
			t.Fatal(err)
		}
		assertRequestExpired(t, s, ref, request.Seq)
	})
	t.Run("deny atomic", testApproveRunDenial)
}

func checkUndecidedRunRequests(t *testing.T) {
	for _, decision := range []string{"approved", "denied", "result"} {
		t.Run(decision, func(t *testing.T) {
			ctx := context.Background()
			s := newStore(t)
			if err := s.AddGoal(ctx, graph.Goal{ID: "g", Title: "goal", Spec: "spec"}, []graph.Task{
				{GoalID: "g", ID: "a", Status: graph.ReadyStatus},
				{GoalID: "g", ID: "b", Status: graph.ReadyStatus},
			}, nil); err != nil {
				t.Fatal(err)
			}
			var want []RunRequest
			for _, id := range []string{"a", "b"} {
				ref := graph.TaskRef{GoalID: "g", ID: id}
				moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
				actionRun(t, s, ref, "implement", graph.NeedsInput)
				moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "Choose?", MaxAttempts: 1})
				want = append(want, addRunRequest(t, s, ref))
			}
			if got, err := s.UndecidedRunRequests(ctx); err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("all tasks undecided=%+v err=%v want=%+v", got, err, want)
			}
			first := want[0]
			var err error
			if decision == "result" {
				err = s.AppendEvent(ctx, first.RunID, "note", fmt.Sprintf(`{"run_result":{"request":%d,"output":"done"}}`, first.Seq), time.Now())
			} else {
				err = s.ApproveRun(ctx, first.Task, first.Seq, decision == "approved", "human")
			}
			if err != nil {
				t.Fatal(err)
			}
			if got, err := s.UndecidedRunRequests(ctx); err != nil || !reflect.DeepEqual(got, want[1:]) {
				t.Fatalf("remaining undecided=%+v err=%v want=%+v", got, err, want[1:])
			}
		})
	}
}

func checkApproveRunConcurrentStores(t *testing.T) {
	path := filepath.Join(t.TempDir(), "requests.sqlite3")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	ref, _ := askedTask(t, first)
	request := addRunRequest(t, first, ref)
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	start := make(chan struct{})
	results := make(chan error, 2)
	for i, s := range []*Store{first, second} {
		go func() {
			<-start
			results <- s.ApproveRun(context.Background(), ref, request.Seq, i == 0, "human")
		}()
	}
	close(start)
	one, two := <-results, <-results
	if !((one == nil && errors.Is(two, ErrRunRequestDecided)) || (two == nil && errors.Is(one, ErrRunRequestDecided))) {
		t.Fatalf("decisions=%v / %v", one, two)
	}
}

func checkRecordRunResultAtomic(t *testing.T) {
	s := newStore(t)
	ref, _ := askedTask(t, s)
	request := addRunRequest(t, s, ref)
	ctx := context.Background()
	result := RunResult{Exit: 7, Output: "check failed\n[exit 7]", Error: "exit status 7", DurationMS: 25}
	if err := s.RecordRunResult(ctx, ref, request.Seq, result); err == nil {
		t.Fatal("unapproved result accepted")
	}
	if err := s.ApproveRun(ctx, ref, request.Seq, true, "human"); err != nil {
		t.Fatal(err)
	}
	latest := endedMaestro(t, s, ref, "succeeded", "", `{"action":"reply","text":"later"}`)
	before := goalUpdateSnapshot(t, s)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_message BEFORE INSERT ON events WHEN json_type(NEW.payload,'$.operator_message')='object' BEGIN SELECT RAISE(ABORT,'message refused'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordRunResult(ctx, ref, request.Seq, result); err == nil || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("result not atomic: %v", err)
	}
	checkHandedOver(t, s, Run{ID: request.RunID, GoalID: ref.GoalID, TaskID: ref.ID}, true)
	if _, err := s.db.Exec("DROP TRIGGER reject_message"); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordRunResult(ctx, ref, request.Seq, result); err != nil {
		t.Fatal(err)
	}
	checkActionNote(t, s, request.RunID, "run_result", map[string]any{"request": float64(request.Seq), "exit": float64(7), "output": result.Output, "error": result.Error, "duration_ms": float64(25)}, 3)
	checkActionNote(t, s, latest, "operator_message", map[string]any{"by": "engine", "text": "# Approved run\nargv: [\"go\",\"env\",\"GOOS\"]\n[exit 7]\ncheck failed\n[exit 7]\nerror: exit status 7"}, 1)
	requests, err := s.RunRequests(ctx, ref)
	result.Request = request.Seq
	approved := true
	request.Approval, request.Result = &approved, &result
	if err != nil || !reflect.DeepEqual(requests, []RunRequest{request}) {
		t.Fatalf("requests=%+v err=%v", requests, err)
	}
	if pending, err := s.PendingRunRequests(ctx); err != nil || len(pending) != 0 {
		t.Fatalf("completed pending=%+v err=%v", pending, err)
	}
	before = goalUpdateSnapshot(t, s)
	if err := s.RecordRunResult(ctx, ref, request.Seq, result); !errors.Is(err, ErrRunRequestDecided) || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("duplicate result=%v", err)
	}
}

func checkCurrentHandover(t *testing.T) {
	for _, row := range []struct {
		name, next string
		failure    graph.Failure
		current    bool
		handed     bool
	}{
		{"needs input escalate", "", graph.NeedsInput, true, true},
		{"other blocked escalate", "", graph.GateFailed, true, true},
		{"new escalate", "escalate", graph.NeedsInput, true, true},
		{"consult after escalate", "consult", graph.NeedsInput, true, true},
		{"running after escalate", "running", graph.NeedsInput, false, true},
		{"reply after escalate", "reply", graph.NeedsInput, false, true},
		{"failed after escalate", "failed", graph.NeedsInput, false, true},
		{"designer after escalate", "designer", graph.NeedsInput, false, true},
		{"limit only", "limit", graph.NeedsInput, false, true},
		{"previous question then limit", "older", graph.NeedsInput, false, true},
		{"command result consumed", "result", graph.NeedsInput, false, false},
		{"command denial consumed", "denied", graph.NeedsInput, false, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			ref := seedUpdateGoal(t, s)
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			blocking := actionRun(t, s, ref, "implement", row.failure)
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: row.failure, Question: "Choose?", MaxAttempts: 1})
			var request RunRequest
			if row.next != "limit" {
				request = addRunRequest(t, s, ref)
			}
			current := advanceHandover(t, s, ref, &blocking, request, row.next)
			if !row.current {
				current = 0
			}
			block := Run{ID: blocking, GoalID: ref.GoalID, TaskID: ref.ID}
			got, err := s.MaestroHandover(context.Background(), block)
			if err != nil || got != current {
				t.Fatalf("current handover=%d err=%v want=%d", got, err, current)
			}
			checkHandedOver(t, s, block, row.handed)
		})
	}
}

func advanceHandover(t *testing.T, s *Store, ref graph.TaskRef, blocking *int64, request RunRequest, next string) int64 {
	ctx := context.Background()
	current := request.MaestroRun
	var err error
	switch next {
	case "escalate":
		current = endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","reason":"again"}`)
	case "consult":
		id := endedMaestro(t, s, ref, "succeeded", "", `{"action":"reply","text":"advice"}`)
		err = s.AppendEvent(ctx, id, "note", `{"maestro_trigger":{"kind":"consult"}}`, time.Now())
	case "running":
		_, err = s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "maestro", StartedAt: time.Now()})
	case "reply":
		endedMaestro(t, s, ref, "succeeded", "", `{"action":"reply","text":"later"}`)
	case "failed":
		endedMaestro(t, s, ref, "failed", graph.ProviderUnavailable, `{"action":"escalate","reason":"unfinished"}`)
	case "designer":
		endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","to":"designer","reason":"consult"}`)
	case "older":
		*blocking = actionRun(t, s, ref, "implement", graph.NeedsInput)
		fallthrough
	case "limit":
		err = s.AppendEvent(ctx, *blocking, "note", `{"maestro":"limit reached"}`, time.Now())
	case "denied":
		err = s.ApproveRun(ctx, ref, request.Seq, false, "human")
	case "result":
		if err = s.ApproveRun(ctx, ref, request.Seq, true, "human"); err == nil {
			err = s.RecordRunResult(ctx, ref, request.Seq, RunResult{Output: "done"})
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	return current
}

func checkHandedOver(t *testing.T, s *Store, blocking Run, want bool) {
	got, err := s.MaestroHandedOver(context.Background(), blocking)
	if err != nil || got != want {
		t.Fatalf("handed over=%v err=%v want=%v", got, err, want)
	}
}

func endedMaestro(t *testing.T, s *Store, ref graph.TaskRef, status string, failure graph.Failure, result string) int64 {
	ctx := context.Background()
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "maestro", Attempt: 1, Round: 1, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, status, failure, result, Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	return id
}

func addRunRequest(t *testing.T, s *Store, ref graph.TaskRef) RunRequest {
	maestro := endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","to":"human","reason":"approve"}`)
	if err := s.RequestRun(context.Background(), ref, maestro, []string{"go", "env", "GOOS"}, "one check", "maestro"); err != nil {
		t.Fatal(err)
	}
	requests, err := s.RunRequests(context.Background(), ref)
	if err != nil || len(requests) == 0 {
		t.Fatalf("requests=%+v err=%v", requests, err)
	}
	return requests[len(requests)-1]
}

func testApproveRunDenial(t *testing.T) {
	s := newStore(t)
	ref, _ := askedTask(t, s)
	request := addRunRequest(t, s, ref)
	latest := endedMaestro(t, s, ref, "succeeded", "", `{"action":"reply","text":"later"}`)
	ctx := context.Background()
	before := goalUpdateSnapshot(t, s)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_message BEFORE INSERT ON events WHEN json_type(NEW.payload,'$.operator_message')='object' BEGIN SELECT RAISE(ABORT,'message refused'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.ApproveRun(ctx, ref, request.Seq, false, "human"); err == nil || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("denial not atomic: %v", err)
	}
	if _, err := s.db.Exec("DROP TRIGGER reject_message"); err != nil {
		t.Fatal(err)
	}
	if err := s.ApproveRun(ctx, ref, request.Seq, false, "human"); err != nil {
		t.Fatal(err)
	}
	checkActionNote(t, s, latest, "operator_message", map[string]any{"by": "human", "text": `명령 승인 거부: ["go","env","GOOS"]`}, 1)
	checkActionNote(t, s, request.RunID, "run_approval", map[string]any{"request": float64(request.Seq), "approve": false, "by": "human"}, 2)
	if pending, err := s.PendingRunRequests(ctx); err != nil || len(pending) != 0 {
		t.Fatalf("denied pending=%+v err=%v", pending, err)
	}
	if err := s.ApproveRun(ctx, ref, request.Seq, true, "human"); !errors.Is(err, ErrRunRequestDecided) {
		t.Fatalf("denial overwritten: %v", err)
	}
}

func assertRequestExpired(t *testing.T, s *Store, ref graph.TaskRef, seq int64) {
	before := goalUpdateSnapshot(t, s)
	for _, err := range []error{s.RunRequestValid(context.Background(), seq), s.ApproveRun(context.Background(), ref, seq, true, "human")} {
		if !errors.Is(err, ErrRunRequestExpired) {
			t.Fatalf("expected expired: %v", err)
		}
	}
	if before != goalUpdateSnapshot(t, s) {
		t.Fatal("expired approval changed notes")
	}
}
