package studio

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

func TestM10T05SettledWallTerminal(t *testing.T) {
	for _, control := range []string{"settled", "cancelled", "usage", "effect", "settlement", "meter"} {
		t.Run(control, func(t *testing.T) {
			s, c := nativeHTTPFixture(t)
			c = nativeBudgetRun(t, s, c, 2, "")
			command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "wall", WindowSteps: 2}}
			r, fresh, err := s.beginLoop(context.Background(), command)
			if err != nil || !fresh {
				t.Fatal(err)
			}
			b := *r.Budget
			b.Limits.WallMilliseconds = wallBudget(1000).WallMilliseconds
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
				b.SettlementUnsettled = []string{"unknown"}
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
			err = NewAgentExecutor(s, ReservationPort{}).finishNativeLoop(ctx, command, &r)
			var terminal []byte
			if scanErr := s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, c.Run).Scan(&terminal); scanErr != nil {
				t.Fatal(scanErr)
			}
			if control != "settled" {
				if len(terminal) != 0 || r.Budget.Resumable {
					t.Fatalf("control sealed: %+v %v", r, err)
				}
				return
			}
			assertM10WallReplay(t, s, c, command, r, terminal, err)
		})
	}
}

func assertM10WallReplay(t *testing.T, s *Store, c CodexDispatchCommand, command LoopCommand, r LoopResult, terminal []byte, err error) {
	t.Helper()
	var fresh bool
	if err != nil || r.Outcome != "budget_exhausted" || r.Budget.Reason != "time_limit" || !r.Budget.Resumable || r.Budget.Checkpoint.Step != 1 || r.Budget.CheckpointRun != c.Run || len(terminal) == 0 {
		t.Fatalf("wall terminal: %+v %v", r, err)
	}
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	replay, fresh, err := reopened.beginLoop(context.Background(), command)
	if err != nil || fresh || !reflect.DeepEqual(r, replay) {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	next := nativeBudgetRun(t, reopened, c, 3, c.Run)
	command.Run = next.Run
	if _, fresh, err = reopened.beginLoop(context.Background(), command); err != nil || !fresh {
		t.Fatalf("successor fenced: %v", err)
	}
}
