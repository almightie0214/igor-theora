package store

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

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
