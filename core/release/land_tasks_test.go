package release

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestLandHistoryCarriesFindingsAcrossSyncAndInterruption(t *testing.T) {
	t.Parallel()
	s, err := store.Open(filepath.Join(t.TempDir(), "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	tasks := []graph.Task{{GoalID: "g", ID: "t", Title: "t", Spec: "t", Status: graph.ReadyStatus}, {GoalID: "g", ID: "fix-1", Title: "fix", Spec: "fix", Status: graph.ReadyStatus}, {GoalID: "g", ID: "sync-1", Title: "sync", Spec: "sync", Status: graph.ReadyStatus}}
	if err := s.AddGoal(ctx, graph.Goal{ID: "g", Title: "g", Spec: "g"}, tasks, nil); err != nil {
		t.Fatal(err)
	}
	tr, err := graph.Next(tasks[1], graph.Event{Kind: graph.AttemptStarted})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(ctx, graph.TaskRef{GoalID: "g", ID: "fix-1"}, tr, testClock{}.Now()); err != nil {
		t.Fatal(err)
	}
	save := func(task, stage, status, result string, failure graph.Failure) int64 {
		id, err := s.StartRun(ctx, store.Run{GoalID: "g", TaskID: task, Attempt: 1, Round: 1, Stage: stage, StartedAt: testClock{}.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(ctx, id, status, failure, result, store.Usage{}, testClock{}.Now()); err != nil {
			t.Fatal(err)
		}
		return id
	}
	save("t", "land", "succeeded", `{"needs":"fix","added_task":"fix-1","findings":[{"severity":"blocking","file":"a.go","summary":"original finding","reason":"missing behavior"}]}`, "")
	save("fix-1", "implement", "succeeded", `{"summary":"original fix","dispositions":[{"finding":1,"action":"fixed","reason":"verified original behavior"}]}`, "")
	save("fix-1", "land", "succeeded", `{"needs":"sync","added_task":"sync-1"}`, "")
	last := save("sync-1", "land", "interrupted", "", graph.Interrupted)
	rn := Runner{Store: s}
	in := Input{Goals: []Goal{{Goal: graph.Goal{ID: "g"}}}}
	if err := rn.prior(ctx, last+1, &in); err != nil {
		t.Fatal(err)
	}
	if len(in.PriorFindings) != 1 || in.PriorFindings[0].Summary != "original finding" || len(in.ImplementerClaims) != 1 || !strings.Contains(in.ImplementerClaims[0], "verified original behavior") {
		t.Fatalf("prior lost through sync %+v", in)
	}
}
