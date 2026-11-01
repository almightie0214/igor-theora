package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkAttemptAdviceEnd(t *testing.T) {
	for _, row := range []struct{ name, verdict string }{
		{"selection", "human"}, {"generation", "human"}, {"directory human", "human"}, {"directory continue", "continue"},
	} {
		t.Run(row.name, func(t *testing.T) {
			f, a, source := attemptAdviceFixture(t, "capture", graph.InternalError, "{}")
			entered, release := make(chan struct{}), make(chan struct{})
			f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
				close(entered)
				select {
				case <-release:
				case <-ctx.Done():
					return codex.Response{}, ctx.Err()
				}
				var id int64
				fmt.Sscan(packetValue(req.Items[0].Text, "Request ID: "), &id)
				return response(attemptAdviceReply(id, row.verdict)), nil
			})
			done := make(chan error, 1)
			go func() { _, err := f.e.attemptAdvice(f.ctx, a, source); done <- err }()
			awaitSignal(t, f.waitCtx, entered)
			switch row.name {
			case "selection":
				scopeSQL(t, f, `UPDATE tasks SET execution_selected=0 WHERE goal_id='g1' AND id='t1'`)
			case "generation":
				scopeSQL(t, f, `UPDATE tasks SET command_generation=command_generation+1 WHERE goal_id='g1' AND id='t1'`)
			default:
				if err := os.WriteFile(filepath.Join(f.dir, ".theora", "decisions"), []byte("not a directory"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			close(release)
			if err := awaitSignal(t, f.waitCtx, done); err == nil {
				t.Fatal("publication rejection returned success")
			}
			children := laneRows(t, f, source)
			if len(children) != 1 || children[0].Status != "failed" || children[0].Failure != graph.InternalError || runUsage(t, f, children[0].ID) != (store.Usage{Input: 5, Output: 3, CachedInput: 2}) {
				t.Fatal("execution not closed with usage", children)
			}
			open, err := f.db.OpenLaneRuns(f.ctx, []int64{source})
			if err != nil || len(open) != 0 {
				t.Fatal("child still running", open, err)
			}
			decisions, err := f.db.Decisions(f.ctx, ref(a.task))
			if err != nil || len(decisions) != 0 {
				t.Fatal("rejected publication created decision", decisions, err)
			}
			questions, err := f.db.HumanQuestions(f.ctx, ref(a.task))
			if err != nil || len(questions) != 0 {
				t.Fatal("rejected publication created question", questions, err)
			}
		})
	}
}
