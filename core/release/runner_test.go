package release

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type testClock struct{}

func (testClock) Now() time.Time { return time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC) }
func (testClock) WithTimeout(ctx context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
	return context.WithCancel(ctx)
}
func TestLandRecordsHideGitOutput(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if err := s.AddGoal(ctx, graph.Goal{ID: "g", Title: "g", Spec: "g"}, []graph.Task{{GoalID: "g", ID: "t", Title: "t", Spec: "t", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	id, err := s.StartRun(ctx, store.Run{GoalID: "g", TaskID: "t", Attempt: 1, Round: 1, Stage: "land", StartedAt: testClock{}.Now()})
	if err != nil {
		t.Fatal(err)
	}
	rn := Runner{Store: s, Clock: testClock{}, ProjectPath: t.TempDir()}
	r := Run{RunID: id}
	if filepath.Base(rn.Path()) != "land" {
		t.Fatal(rn.Path())
	}
	rec := gitops.CommandResult{Argv: []string{"git", "push", "--", "origin", "head:refs/heads/main"}, ExitCode: 1, Stdout: "credential", Stderr: "secret"}
	if err := rn.records(ctx, &r, []gitops.CommandResult{rec}, nil, true); err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(ctx, id)
	if err != nil || len(events) != 2 {
		t.Fatalf("events %v %v", events, err)
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(events[1].Payload), &fields); err != nil {
		t.Fatal(err)
	}
	if fields["stdout"] != nil || fields["stderr"] != nil || fields["exit_code"] != float64(1) {
		t.Fatalf("git record %v", fields)
	}
}
