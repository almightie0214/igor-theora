package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func checkAttemptAdviceHumanCurrent(t *testing.T) {
	for _, row := range []struct{ name, change string }{
		{"definition", `UPDATE tasks SET spec='changed' WHERE goal_id='g' AND id='a'`},
		{"generation", `UPDATE tasks SET command_generation=command_generation+1 WHERE goal_id='g' AND id='a'`},
		{"selection", `UPDATE tasks SET execution_selected=0 WHERE goal_id='g' AND id='a'`},
		{"attempt", `UPDATE tasks SET attempt=2 WHERE goal_id='g' AND id='a'`},
	} {
		for _, display := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/display=%t", row.name, display), func(t *testing.T) {
				s := newStore(t)
				ctx := context.Background()
				ref := addTasks(t, s)
				moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
				humanQuestionActive(t, s)
				if _, err := s.db.Exec(`UPDATE tasks SET execution_selected=1 WHERE goal_id='g' AND id='a'`); err != nil {
					t.Fatal(err)
				}
				id := newAttemptSource(t, s, ref, Run{Stage: "capture"}, "failed", graph.InternalError, "{}")
				at := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
				source, err := s.RecordAttemptAdvice(ctx, ref, id, at)
				if err != nil {
					t.Fatal(err)
				}
				child, err := s.StartAdvisor(ctx, id, source.Seq, "failure", source.Payload, at)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := s.db.Exec(row.change); err != nil {
					t.Fatal(err)
				}
				result := fmt.Sprintf(`{"request_id":%d,"call_id":"human-submit","verdict":"human","category":"outcome","need":"choose result","reason":"requires user","recommendation":"keep result"}`, source.Seq)
				if display {
					_, _, err = s.FinishTaskAdvisor(ctx, child.ID, "succeeded", "", result, Usage{}, at, "", "sandbox", "need\nreason\nrecommendation")
				} else {
					err = s.FinishAdvisor(ctx, child.ID, "succeeded", "", result, Usage{}, at)
				}
				if err == nil {
					t.Fatal("stale execution published a new human question")
				}
				inputCount(t, s.db, `SELECT COUNT(*) FROM events WHERE json_type(payload,'$.human_question')='object' OR json_type(payload,'$.decision')='object'`, 0)
				inputCount(t, s.db, `SELECT COUNT(*) FROM design_chats WHERE task_id IS NOT NULL`, 0)
				inputCount(t, s.db, `SELECT COUNT(*) FROM runs WHERE stage='advisor' AND status='running'`, 1)
			})
		}
	}
}
