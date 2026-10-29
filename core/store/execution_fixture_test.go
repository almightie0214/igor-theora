package store

import (
	"context"

	"github.com/almightie0214/igor-theora/core/graph"
	"path/filepath"

	"testing"
)

func executionProject(t *testing.T) string { return filepath.Join(t.TempDir(), "core.sqlite3") }

func seedOldControl(t *testing.T, s *Store, withRow bool) {
	for _, query := range []string{
		`DROP TABLE run_control`,
		`CREATE TABLE run_control (id INTEGER PRIMARY KEY CHECK (id=1),
		 mode TEXT NOT NULL CHECK (mode IN ('stopped','running','until','draining')),
		 target TEXT NOT NULL DEFAULT '', execution_contract INTEGER NOT NULL DEFAULT 0 CHECK (execution_contract IN (0,1)),
		 auto_start INTEGER NOT NULL DEFAULT 0 CHECK (auto_start IN (0,1)),
		 command_generation INTEGER NOT NULL DEFAULT 0 CHECK (command_generation >= 0))`,
	} {
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if withRow {
		if _, err := s.db.Exec(`INSERT INTO run_control VALUES(1,'running','g/a',1,1,7)`); err != nil {
			t.Fatal(err)
		}
	}
}

func addExecutionGoal(t *testing.T, s *Store, goal string, ids ...string) {
	var tasks []graph.Task
	var edges []graph.Edge
	for i, id := range ids {
		status := graph.ReadyStatus
		if i > 0 {
			status = graph.Pending
			edges = append(edges, graph.Edge{GoalID: goal, From: ids[i-1], To: id})
		}
		tasks = append(tasks, graph.Task{GoalID: goal, ID: id, Title: id, Spec: id, Status: status, Touches: []string{goal + "/" + id}})
	}
	if err := s.AddGoal(context.Background(), graph.Goal{ID: goal, Title: goal, Spec: goal}, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func executionState(t *testing.T, s *Store, goal, id string) TaskExecution {
	state, err := s.TaskExecution(context.Background(), graph.TaskRef{GoalID: goal, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func newExecutionStore(t *testing.T) (*Store, string) {
	path := executionProject(t)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s, path
}

func executionCommand(t *testing.T, s *Store, generation int64, scope, action, target string) int64 {
	got, err := s.SelectExecution(context.Background(), ExecutionRequest{Scope: scope, Action: action, Target: target, ExpectedGeneration: generation})
	if err != nil || got != generation+1 {
		t.Fatalf("%s %s %s at %d: generation=%d, %v", scope, action, target, generation, got, err)
	}
	return got
}
