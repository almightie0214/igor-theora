package store

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestTaskClaims(t *testing.T) {
	for _, row := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"Holders", checkClaimHolders},
		{"ConcurrentClaims", checkConcurrentClaims},
		{"RejectInvalidOwnerAndAllowed", checkClaimRejections},
		{"ReadsAndLifetime", checkClaimLifetime},
		{"StartRace", checkClaimStartRace},
		{"StartRules", checkClaimStartRules},
		{"AtomicWrites", checkClaimAtomicWrites},
	} {
		t.Run(row.name, row.check)
	}
}

func claimTime() time.Time { return time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC) }

func seedClaimTasks(t *testing.T, s *Store, labels ...string) {
	t.Helper()
	var tasks []graph.Task
	for _, label := range labels {
		tasks = append(tasks, graph.Task{Title: label, Spec: label, Status: graph.ReadyStatus, Touches: []string{label + "/"}, Allowed: []string{label + "/"}})
	}
	if err := s.AddGoal(t.Context(), graph.Goal{Title: "g", Spec: "g"}, tasks, nil); err != nil {
		t.Fatal(err)
	}
}

func claimRun(t *testing.T, s *Store, id string) int64 {
	t.Helper()
	ref := graph.TaskRef{GoalID: "G-1", ID: id}
	task := moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	run, err := s.StartRun(t.Context(), Run{GoalID: "G-1", TaskID: id, Attempt: task.Attempt, Round: 1, Stage: "implement", StartedAt: claimTime()})
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func mustClaim(t *testing.T, s *Store, run int64, paths, shared []string, want ...string) {
	t.Helper()
	holders, err := s.ClaimPaths(t.Context(), run, paths, shared, claimTime())
	var got []string
	for _, holder := range holders {
		got = append(got, holder.GoalID+"/"+holder.ID)
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("claim %v holders=%v want=%v: %v", paths, got, want, err)
	}
}

func claimRestartValue(t *testing.T, s *Store, id, path string) int {
	t.Helper()
	var value int
	if err := s.db.QueryRow("SELECT restart_attempt FROM task_claims WHERE goal_id='G-1' AND task_id=? AND path=?", id, path).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func checkClaimHolders(t *testing.T) {
	for _, row := range []struct {
		name, path string
		shared     []string
		holder     bool
	}{
		{"Touches", "b/file", nil, true},
		{"Claims", "extension/file", nil, true},
		{"Shared", "shared/file", []string{"shared/"}, false},
		{"Self", "own/file", nil, false},
		{"Ready", "c/file", nil, false},
		{"Compare", "isolated/file", nil, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			seedClaimTasks(t, s, "a", "b", "c", "isolated")
			a, b := claimRun(t, s, "T-1"), claimRun(t, s, "T-2")
			if _, err := s.db.Exec(`UPDATE tasks SET compare='{"pair":1}' WHERE goal_id='G-1' AND id='T-4'`); err != nil {
				t.Fatal(err)
			}
			isolated := claimRun(t, s, "T-4")
			mustClaim(t, s, b, []string{"extension/", "shared/"}, nil)
			mustClaim(t, s, a, []string{"own/"}, nil)
			mustClaim(t, s, isolated, []string{"b/file"}, nil) // isolated claimant never yields
			var want []string
			if row.holder {
				want = []string{"G-1/T-2"}
			}
			mustClaim(t, s, a, []string{row.path}, row.shared, want...)
			restart := claimRestartValue(t, s, "T-1", row.path)
			wantRestart := 0
			if row.holder {
				wantRestart = 1
			}
			if restart != wantRestart {
				t.Fatalf("restart=%d want=%d", restart, wantRestart)
			}
			if row.holder {
				// A later nonblocking request cannot erase the durable stop instruction.
				moveTask(t, s, graph.TaskRef{GoalID: "G-1", ID: "T-2"}, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
				mustClaim(t, s, a, []string{row.path}, row.shared)
				if claimRestartValue(t, s, "T-1", row.path) != 1 {
					t.Fatal("restart marker decreased")
				}
			}
		})
	}
}

func checkConcurrentClaims(t *testing.T) {
	s, path := newExecutionStore(t)
	seedClaimTasks(t, s, "a", "b")
	runs := []int64{claimRun(t, s, "T-1"), claimRun(t, s, "T-2")}
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	start := make(chan struct{})
	type result struct {
		index   int
		holders []graph.TaskRef
		err     error
	}
	results := make(chan result, 2)
	ctx := contractContext(t)
	for i, writer := range []*Store{s, other} {
		go func() {
			<-start
			holders, err := writer.ClaimPaths(ctx, runs[i], []string{"extension/"}, nil, claimTime())
			results <- result{i, holders, err}
		}()
	}
	close(start)
	empty := 0
	for range 2 {
		var r result
		select {
		case r = <-results:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if r.err != nil {
			t.Fatal(r.err)
		}
		id := []string{"T-1", "T-2"}[r.index]
		marker := claimRestartValue(t, s, id, "extension/")
		if len(r.holders) == 0 {
			empty++
			if marker != 0 {
				t.Fatal(marker)
			}
		} else {
			if len(r.holders) != 1 || r.holders[0].ID != []string{"T-2", "T-1"}[r.index] || marker != 1 {
				t.Fatalf("loser: %+v marker=%d", r, marker)
			}
		}
	}
	if empty != 1 {
		t.Fatalf("uncontested writers=%d, want 1", empty)
	}
}

func checkClaimRejections(t *testing.T) {
	for _, kind := range []string{"Allowed", "Lane", "Review", "Missing", "OldAttempt", "TaskNotRunning", "FinishedRun"} {
		t.Run(kind, func(t *testing.T) {
			s := newStore(t)
			seedClaimTasks(t, s, "a")
			run := claimRun(t, s, "T-1")
			run, paths := invalidClaimInput(t, s, run, kind)
			before := goalUpdateSnapshot(t, s, "tasks", "runs", "task_claims")
			_, err := s.ClaimPaths(t.Context(), run, paths, nil, claimTime())
			var invalid *DecisionInputError
			if !errors.As(err, &invalid) {
				t.Fatalf("expected input error: %v", err)
			}
			if kind == "Allowed" && !strings.Contains(err.Error(), "a/file") {
				t.Fatal(err)
			}
			if before != goalUpdateSnapshot(t, s, "tasks", "runs", "task_claims") {
				t.Fatal("rejected claim wrote data")
			}
		})
	}
}

func invalidClaimInput(t *testing.T, s *Store, run int64, kind string) (int64, []string) {
	t.Helper()
	paths := []string{"outside/"}
	switch kind {
	case "Allowed":
		paths = []string{"outside/", "a/file"}
	case "Lane":
		var err error
		run, err = s.StartRun(t.Context(), Run{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Round: 1, Stage: "implement", ParentRun: run, StartedAt: claimTime()})
		if err != nil {
			t.Fatal(err)
		}
	case "Review":
		var err error
		run, err = s.StartRun(t.Context(), Run{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Round: 1, Stage: "review", StartedAt: claimTime()})
		if err != nil {
			t.Fatal(err)
		}
	case "Missing":
		run = 99999
	case "OldAttempt":
		if _, err := s.db.Exec("UPDATE tasks SET attempt=2 WHERE goal_id='G-1' AND id='T-1'"); err != nil {
			t.Fatal(err)
		}
	case "TaskNotRunning":
		if _, err := s.db.Exec("UPDATE tasks SET status='ready' WHERE goal_id='G-1' AND id='T-1'"); err != nil {
			t.Fatal(err)
		}
	case "FinishedRun":
		if err := s.FinishRun(t.Context(), run, "succeeded", "", "{}", claimTime()); err != nil {
			t.Fatal(err)
		}
	}
	return run, paths
}

func assertClaimReads(t *testing.T, s *Store, id string, paths []string, restart bool) {
	t.Helper()
	task, err := s.Task(t.Context(), graph.TaskRef{GoalID: "G-1", ID: id})
	if err != nil {
		t.Fatal(err)
	}
	running, err := s.RunningTasks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	tasks, _, err := s.Graph(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range [][]graph.Task{{task}, running, tasks} {
		found := false
		for _, row := range group {
			if row.GoalID != "G-1" || row.ID != id {
				continue
			}
			found = true
			if !slices.Equal(row.Claims, paths) || row.ClaimRestart != restart {
				t.Fatalf("claims read: %+v want paths=%v restart=%v", row, paths, restart)
			}
		}
		if !found && task.Status == graph.Running {
			t.Fatalf("missing running task %s", id)
		}
	}
}

func checkClaimLifetime(t *testing.T) {
	for _, end := range []string{"Done", "Close"} {
		t.Run(end, func(t *testing.T) {
			s := newStore(t)
			seedClaimTasks(t, s, "a", "b")
			a := claimRun(t, s, "T-1")
			claimRun(t, s, "T-2")
			before, err := s.Task(t.Context(), graph.TaskRef{GoalID: "G-1", ID: "T-1"})
			if err != nil {
				t.Fatal(err)
			}
			card := claimCard(t, s)
			mustClaim(t, s, a, []string{"b/file"}, nil, "G-1/T-2")
			if claimCard(t, s) != card {
				t.Fatal("claim changed Goal card")
			}
			assertClaimReads(t, s, "T-1", []string{"b/file"}, true)
			// Advancing the attempt leaves the Task-scoped reservation but not a current restart.
			if _, err := s.db.Exec("UPDATE tasks SET attempt=2 WHERE goal_id='G-1' AND id='T-1'"); err != nil {
				t.Fatal(err)
			}
			assertClaimReads(t, s, "T-1", []string{"b/file"}, false)
			if end == "Done" {
				moveTask(t, s, graph.TaskRef{GoalID: "G-1", ID: "T-1"}, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
			} else {
				closeClaimGoal(t, s)
			}
			assertClaimReads(t, s, "T-1", nil, false)
			after, err := s.Task(t.Context(), graph.TaskRef{GoalID: "G-1", ID: "T-1"})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before.Touches, after.Touches) || !reflect.DeepEqual(before.Allowed, after.Allowed) || before.Spec != after.Spec {
				t.Fatal("claim changed card declaration")
			}
			var count int
			if err := s.db.QueryRow("SELECT COUNT(*) FROM task_claims WHERE goal_id='G-1' AND task_id='T-1'").Scan(&count); err != nil || count != 0 {
				t.Fatalf("claims survived end: %d %v", count, err)
			}
		})
	}
}

func claimCard(t *testing.T, s *Store) string {
	t.Helper()
	goal, tasks, edges, err := s.GoalCard(t.Context(), "G-1")
	if err != nil {
		t.Fatal(err)
	}
	card, err := graph.FormatGoalCard(goal, tasks, edges)
	if err != nil {
		t.Fatal(err)
	}
	return card
}

func closeClaimGoal(t *testing.T, s *Store) {
	t.Helper()
	for _, id := range []string{"T-1", "T-2"} {
		if _, err := s.db.Exec("UPDATE tasks SET status='paused' WHERE goal_id='G-1' AND id=?", id); err != nil {
			t.Fatal(err)
		}
	}
	runs, err := s.RunningRuns(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range runs {
		if err := s.FinishRun(t.Context(), run.ID, "interrupted", graph.Interrupted, "", claimTime()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.CloseGoal(t.Context(), "G-1", "finished", "human"); err != nil {
		t.Fatal(err)
	}
}

func startClaimTask(t *testing.T, s *Store, id string, kind graph.EventKind, shared []string) error {
	t.Helper()
	ref := graph.TaskRef{GoalID: "G-1", ID: id}
	task, err := s.Task(t.Context(), ref)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := graph.Next(task, graph.Event{Kind: kind, AllDependenciesDone: true})
	if err != nil {
		t.Fatal(err)
	}
	return s.StartTransition(t.Context(), ref, tr, shared, claimTime())
}

func checkClaimStartRace(t *testing.T) {
	for _, first := range []string{"Claim", "Start", "Paused"} {
		t.Run(first, func(t *testing.T) {
			s := newStore(t)
			seedClaimTasks(t, s, "a", "b")
			a := claimRun(t, s, "T-1")
			event := graph.AttemptStarted
			if first == "Paused" {
				executionCommand(t, s, 0, "task", "start", "G-1/T-2")
				claimRun(t, s, "T-2")
				moveTask(t, s, graph.TaskRef{GoalID: "G-1", ID: "T-2"}, graph.Event{Kind: graph.AnswerWaitExpired})
				event = graph.ExecutionStarted
			}
			before, err := s.Task(t.Context(), graph.TaskRef{GoalID: "G-1", ID: "T-2"})
			if err != nil {
				t.Fatal(err)
			}
			// Admission's snapshot predates the extension in the Claim and Paused rows.
			if _, err := s.RunningTasks(t.Context()); err != nil {
				t.Fatal(err)
			}
			if first == "Start" {
				if err := startClaimTask(t, s, "T-2", event, nil); err != nil {
					t.Fatal(err)
				}
				mustClaim(t, s, a, []string{"b/file"}, nil, "G-1/T-2")
				if claimRestartValue(t, s, "T-1", "b/file") != 1 {
					t.Fatal("missing restart")
				}
				task, err := s.Task(t.Context(), graph.TaskRef{GoalID: "G-1", ID: "T-2"})
				if err != nil || task.Status != graph.Running {
					t.Fatal(task, err)
				}
				return
			}
			mustClaim(t, s, a, []string{"b/file"}, nil)
			snapshot := goalUpdateSnapshot(t, s, "tasks", "runs", "task_claims")
			err = startClaimTask(t, s, "T-2", event, nil)
			var held *ErrTouchesHeld
			if !errors.As(err, &held) || len(held.Holders) != 1 || held.Holders[0].ID != "T-1" {
				t.Fatalf("start: %v", err)
			}
			after, err := s.Task(t.Context(), graph.TaskRef{GoalID: "G-1", ID: "T-2"})
			if err != nil || !reflect.DeepEqual(before, after) || snapshot != goalUpdateSnapshot(t, s, "tasks", "runs", "task_claims") {
				t.Fatalf("rejected start changed data: %+v %v", after, err)
			}
		})
	}
}

func checkClaimStartRules(t *testing.T) {
	t.Run("InvalidTransition", func(t *testing.T) {
		s := newStore(t)
		seedClaimTasks(t, s, "a", "b")
		err := s.StartTransition(t.Context(), graph.TaskRef{GoalID: "G-1", ID: "T-2"}, graph.Transition{From: graph.ReadyStatus, To: graph.Running, Attempt: 99}, nil, claimTime())
		if !errors.Is(err, graph.ErrTransitionNotAllowed) {
			t.Fatalf("invalid start: %v", err)
		}
	})
	for _, kind := range []string{"Disjoint", "CompareStart", "CompareHolder", "Shared", "Global", "StartingClaims"} {
		t.Run(kind, func(t *testing.T) {
			s := newStore(t)
			seedClaimTasks(t, s, "a", "b")
			a := claimRun(t, s, "T-1")
			shared, blocked := claimStartFixture(t, s, a, kind)
			err := startClaimTask(t, s, "T-2", graph.AttemptStarted, shared)
			var held *ErrTouchesHeld
			if blocked {
				if !errors.As(err, &held) {
					t.Fatalf("expected held: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			task, err := s.Task(t.Context(), graph.TaskRef{GoalID: "G-1", ID: "T-2"})
			if err != nil || task.Status != graph.Running || task.Attempt != 1 {
				t.Fatal(task, err)
			}
		})
	}
}

func claimStartFixture(t *testing.T, s *Store, a int64, kind string) ([]string, bool) {
	t.Helper()
	var shared []string
	blocked := false
	switch kind {
	case "Disjoint":
		mustClaim(t, s, a, []string{"extension/"}, nil)
	case "CompareStart":
		mustClaim(t, s, a, []string{"b/"}, nil)
		if _, err := s.db.Exec(`UPDATE tasks SET compare='{"pair":1}' WHERE goal_id='G-1' AND id='T-2'`); err != nil {
			t.Fatal(err)
		}
	case "CompareHolder":
		mustClaim(t, s, a, []string{"b/"}, nil)
		if _, err := s.db.Exec(`UPDATE tasks SET compare='{"pair":1}' WHERE goal_id='G-1' AND id='T-1'`); err != nil {
			t.Fatal(err)
		}
	case "Shared":
		mustClaim(t, s, a, []string{"b/"}, nil)
		shared = []string{"b/"}
	case "Global":
		mustClaim(t, s, a, []string{"extension/"}, nil)
		if _, err := s.db.Exec(`UPDATE tasks SET touches='[]' WHERE goal_id='G-1' AND id='T-1'`); err != nil {
			t.Fatal(err)
		}
		blocked = true
	case "StartingClaims":
		executionCommand(t, s, 0, "task", "start", "G-1/T-2")
		b := claimRun(t, s, "T-2")
		mustClaim(t, s, b, []string{"a/file"}, nil, "G-1/T-1")
		if err := s.FinishRun(t.Context(), b, "interrupted", graph.Interrupted, "{}", claimTime()); err != nil {
			t.Fatal(err)
		}
		ref := graph.TaskRef{GoalID: "G-1", ID: "T-2"}
		if err := s.RestartAttempt(t.Context(), ref, 1, claimTime()); err != nil {
			t.Fatal(err)
		}
		checkRestartTask(t, s, ref, graph.ReadyStatus, 2, "")
		assertClaimReads(t, s, "T-2", []string{"a/file"}, false)
		blocked = true
	}
	return shared, blocked
}

func checkClaimAtomicWrites(t *testing.T) {
	s := newStore(t)
	seedClaimTasks(t, s, "a", "b")
	a := claimRun(t, s, "T-1")
	if _, err := s.db.Exec(`CREATE TRIGGER reject_claim BEFORE INSERT ON task_claims WHEN NEW.path='fail' BEGIN SELECT RAISE(ABORT,'claim failure'); END`); err != nil {
		t.Fatal(err)
	}
	before := goalUpdateSnapshot(t, s, "tasks", "task_claims")
	if _, err := s.ClaimPaths(t.Context(), a, []string{"ok", "fail"}, nil, claimTime()); err == nil || !strings.Contains(err.Error(), "claim failure") {
		t.Fatalf("write failure: %v", err)
	}
	if before != goalUpdateSnapshot(t, s, "tasks", "task_claims") {
		t.Fatal("partial claims committed")
	}
	mustClaim(t, s, a, []string{"outside/"}, nil)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_claim_delete BEFORE DELETE ON task_claims BEGIN SELECT RAISE(ABORT,'delete failure'); END`); err != nil {
		t.Fatal(err)
	}
	before = goalUpdateSnapshot(t, s, "tasks", "task_claims")
	task, err := s.Task(t.Context(), graph.TaskRef{GoalID: "G-1", ID: "T-1"})
	if err != nil {
		t.Fatal(err)
	}
	tr, err := graph.Next(task, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
	if err != nil {
		t.Fatal(err)
	}
	err = s.ApplyTransition(t.Context(), graph.TaskRef{GoalID: "G-1", ID: "T-1"}, tr, claimTime())
	if err == nil || !strings.Contains(err.Error(), "delete failure") || before != goalUpdateSnapshot(t, s, "tasks", "task_claims") {
		t.Fatalf("end and cleanup not atomic: %v", err)
	}
}
