package studio

import (
	"context"
	"encoding/json"
	"testing"
)

func TestElapsedTimeNeverSealsInterruptedRun(t *testing.T) {
	for _, control := range []string{"settled", "cancelled", "usage", "effect", "settlement", "meter"} {
		t.Run(control, func(t *testing.T) {
			s, c := nativeHTTPFixture(t)
			c = preparedBudgetRun(t, s, c, 2, "")
			command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "wall", WindowSteps: 2}}
			r, fresh, err := s.beginLoop(context.Background(), command)
			if err != nil || !fresh {
				t.Fatal(err)
			}
			b := *r.Budget
			b.WallMilliseconds = 1112
			switch control {
			case "meter":
				b.Limits.CostMicros = &BudgetLimit{Value: 100}
				b.CostMicros = nil
			case "usage":
				b.Unsettled = []string{"unknown"}
			case "effect":
				b.UnsettledEffects = []string{"unknown"}
			case "settlement":
				b.UnsettledEffects = []string{"unknown"}
			}
			raw, err := json.Marshal(b)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.db.Exec(`UPDATE studio_budget_accounts SET summary=? WHERE head=?`, raw, c.Run); err != nil {
				t.Fatal(err)
			}
			r.Run, r.Outcome = c.Run, "interrupted"
			r.Progress.Step = 1
			ctx := context.Background()
			if control == "cancelled" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			err = NewAgentExecutor(s, ExecutionAuthority{}).finishAgentLoop(ctx, command, &r)
			var terminal []byte
			if scanErr := s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, c.Run).Scan(&terminal); scanErr != nil {
				t.Fatal(scanErr)
			}
			{
				if len(terminal) != 0 || r.Budget.Resumable {
					t.Fatalf("control sealed: %+v %v", r, err)
				}
				return
			}
		})
	}
}
