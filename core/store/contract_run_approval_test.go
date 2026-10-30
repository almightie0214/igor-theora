package store

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func checkCurrentHandover(t *testing.T) {
	for _, row := range []struct {
		name, next      string
		failure         graph.Failure
		current, handed bool
	}{
		{"needs input escalate", "", graph.Failure("needs_input"), true, true},
		{"other blocked escalate", "", graph.GateFailed, true, true},
		{"new escalate", "escalate", graph.Failure("needs_input"), true, true},
		{"consult after escalate", "consult", graph.Failure("needs_input"), true, true},
		{"running after escalate", "running", graph.Failure("needs_input"), false, true},
		{"reply after escalate", "reply", graph.Failure("needs_input"), false, true},
		{"failed after escalate", "failed", graph.Failure("needs_input"), false, true},
		{"designer after escalate", "designer", graph.Failure("needs_input"), false, true},
		{"limit only", "limit", graph.Failure("needs_input"), false, true},
		{"previous question then limit", "older", graph.Failure("needs_input"), false, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			ref := seedUpdateGoal(t, s)
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			blocking := actionRun(t, s, ref, "implement", row.failure)
			if _, err := s.db.Exec(`UPDATE tasks SET status='blocked',blocked_reason=CASE WHEN ?='needs_input' THEN 'needs_input: Choose?' ELSE ? END WHERE goal_id=? AND id=?`, row.failure, row.failure, ref.GoalID, ref.ID); err != nil {
				t.Fatal(err)
			}
			var current int64
			if row.next != "limit" {
				current = endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","to":"human","reason":"question"}`)
			}
			ctx := context.Background()
			var err error
			switch row.next {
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
				blocking = actionRun(t, s, ref, "implement", graph.Failure("needs_input"))
				fallthrough
			case "limit":
				err = s.AppendEvent(ctx, blocking, "note", `{"maestro":"limit reached"}`, time.Now())
			}
			if err != nil {
				t.Fatal(err)
			}
			if !row.current {
				current = 0
			}
			block := Run{ID: blocking, GoalID: ref.GoalID, TaskID: ref.ID}
			got, err := s.MaestroHandover(ctx, block)
			if err != nil || got != current {
				t.Fatalf("current handover=%d err=%v want=%d", got, err, current)
			}
			checkHandedOver(t, s, block, row.handed)
		})
	}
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
