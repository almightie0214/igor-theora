package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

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

func TestRequestRunNote(t *testing.T) {
	s := newStore(t)
	ref, block := askedTask(t, s)
	ctx := context.Background()
	if _, err := s.db.Exec("UPDATE runs SET worktree='attempt-tree' WHERE id=?", block); err != nil {
		t.Fatal(err)
	}
	request := addRunRequest(t, s, ref)
	want := RunRequest{Seq: request.Seq, RunID: block, MaestroRun: request.MaestroRun, Task: ref,
		Worktree: "attempt-tree", Reason: "one check", By: "maestro", Argv: []string{"go", "env", "GOOS"}}
	if !reflect.DeepEqual(request, want) || request.Seq <= 0 || request.MaestroRun <= block {
		t.Fatalf("request=%+v", request)
	}
	events, err := s.Events(ctx, block)
	if err != nil || len(events) != 1 || events[0].Seq != request.Seq || events[0].Kind != "note" {
		t.Fatalf("events=%+v err=%v", events, err)
	}
	var note struct {
		Request struct {
			Argv       []string
			Reason, By string
			MaestroRun int64 `json:"maestro_run"`
		} `json:"run_request"`
	}
	if err := json.Unmarshal([]byte(events[0].Payload), &note); err != nil || note.Request.MaestroRun != request.MaestroRun || note.Request.By != "maestro" || !reflect.DeepEqual(note.Request.Argv, request.Argv) {
		t.Fatalf("note=%s err=%v", events[0].Payload, err)
	}
	later := endedMaestro(t, s, ref, "succeeded", "", `{"action":"reply","text":"later"}`)
	before := goalUpdateSnapshot(t, s)
	if err := s.RequestRun(ctx, ref, later, []string{"go"}, "again", "maestro"); err == nil || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("duplicate request: %v", err)
	}
	t.Run("no blocking run", func(t *testing.T) {
		empty := newStore(t)
		emptyRef := addTasks(t, empty)
		maestro := endedMaestro(t, empty, emptyRef, "succeeded", "", `{}`)
		if err := empty.RequestRun(ctx, emptyRef, maestro, []string{"go"}, "check", "maestro"); err == nil {
			t.Fatal("request without blocking run accepted")
		}
		if requests, err := empty.RunRequests(ctx, emptyRef); err != nil || len(requests) != 0 {
			t.Fatalf("request without blocking run left notes: %+v %v", requests, err)
		}
	})
}

func TestRequestRunOuterMerge(t *testing.T) {
	s := newStore(t)
	ref, _ := askedTask(t, s)
	merge := actionRun(t, s, ref, "merge", graph.NeedsInput)
	actionRun(t, s, ref, "gate", graph.MergedGateFailed)
	request := addRunRequest(t, s, ref)
	if request.RunID != merge {
		t.Fatalf("request run=%d want merge=%d", request.RunID, merge)
	}
	if err := s.RunRequestValid(context.Background(), request.Seq); err != nil {
		t.Fatal(err)
	}
}

func TestApproveRunOnce(t *testing.T) {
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

func TestRecordRunResultAtomic(t *testing.T) {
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

func TestRunRequestPendingIncludesExpired(t *testing.T) {
	s := newStore(t)
	ref, _ := askedTask(t, s)
	ctx := context.Background()
	first := addRunRequest(t, s, ref)
	if err := s.ApproveRun(ctx, ref, first.Seq, true, "human"); err != nil {
		t.Fatal(err)
	}
	if err := s.Retry(ctx, ref, "human"); err != nil {
		t.Fatal(err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	actionRun(t, s, ref, "implement", graph.NeedsInput)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "Again?", MaxAttempts: 1})
	second := addRunRequest(t, s, ref)
	if err := s.ApproveRun(ctx, ref, second.Seq, true, "human"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseGoal(ctx, ref.GoalID, "withdrawn", "human"); err != nil {
		t.Fatal(err)
	}
	pending, err := s.PendingRunRequests(ctx)
	if err != nil || len(pending) != 2 || pending[0].Seq != first.Seq || pending[1].Seq != second.Seq {
		t.Fatalf("pending=%+v err=%v", pending, err)
	}
	for _, request := range pending {
		if err := s.RunRequestValid(ctx, request.Seq); !errors.Is(err, ErrRunRequestExpired) {
			t.Fatalf("expected expired: %v", err)
		}
		if err := s.RecordRunResult(ctx, ref, request.Seq, RunResult{Error: "expired"}); err != nil {
			t.Fatal(err)
		}
	}
	if pending, err := s.PendingRunRequests(ctx); err != nil || len(pending) != 0 {
		t.Fatalf("expired completion=%+v err=%v", pending, err)
	}
}

func TestApproveRunConcurrentStores(t *testing.T) {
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

func TestRequestRunInvalidInput(t *testing.T) {
	s := newStore(t)
	ref, _ := askedTask(t, s)
	ctx := context.Background()
	maestro := endedMaestro(t, s, ref, "succeeded", "", `{}`)
	before := goalUpdateSnapshot(t, s)
	for _, err := range []error{
		s.RequestRun(ctx, ref, maestro, nil, "check", "maestro"),
		s.RequestRun(ctx, ref, maestro, []string{"go", ""}, "check", "maestro"),
		s.RequestRun(ctx, ref, maestro, []string{strings.Repeat("x", 4097)}, "check", "maestro"),
		s.RequestRun(ctx, ref, maestro, []string{"go"}, " ", "maestro"),
		s.RequestRun(ctx, ref, maestro, []string{"go"}, "check", "human"),
		s.RequestRun(ctx, graph.TaskRef{GoalID: ref.GoalID, ID: "b"}, maestro, []string{"go"}, "check", "maestro"),
		s.ApproveRun(ctx, ref, 999, true, "human"),
		s.ApproveRun(ctx, ref, 999, true, "maestro"),
	} {
		if err == nil {
			t.Fatal("invalid request accepted")
		}
	}
	if before != goalUpdateSnapshot(t, s) {
		t.Fatal("invalid request changed state")
	}
	if err := s.Tell(ctx, ref, "output", "engine"); err != nil {
		t.Fatal(err)
	}
	messages, err := s.OperatorMessages(ctx, ref)
	if err != nil || len(messages) != 1 || !strings.Contains(messages[0].Payload, `"by":"engine"`) {
		t.Fatalf("engine message=%+v err=%v", messages, err)
	}
	// An event of another kind must never become an actionable request.
	if err := s.AppendEvent(ctx, maestro, "tool_call", `{"run_request":{"argv":["go"]}}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	if requests, err := s.RunRequests(ctx, ref); err != nil || len(requests) != 0 {
		t.Fatalf("non-note requests=%+v err=%v", requests, err)
	}
}
