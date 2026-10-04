package flow

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func developmentCounts(t *testing.T, r Root) []int {
	t.Helper()
	var counts []int
	for _, table := range []string{"flow_work_units", "flow_work_progress", "flow_artifacts", "flow_events", "flow_receipts", "flow_execution_resources"} {
		var count int
		if err := r.store.db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		counts = append(counts, count)
	}
	return counts
}

func assertDevelopmentObservationDelta(t *testing.T, r Root, c SettleCommand, before []int) {
	t.Helper()
	want := append([]int(nil), before...)
	// Observation preserves immutable resource history and changes no accepted work.
	if after := developmentCounts(t, r); !reflect.DeepEqual(want, after) {
		t.Fatalf("business state changed beyond observation: %v -> %v, want %v", before, after, want)
	}
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_execution_records WHERE id=?", c.RunID).Scan(&state); err != nil || state != "observed" {
		t.Fatalf("source observation: %s %v", state, err)
	}
	var observations int
	digest := commandDigest("result", canonicalResult(c))
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_execution_observations WHERE project=? AND run_id=? AND result_digest=?", c.Project, c.RunID, digest[:]).Scan(&observations); err != nil || observations != 1 {
		t.Fatal("native result observation was not retained exactly once", observations, err)
	}
	var artifacts int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?", c.RunID).Scan(&artifacts); err != nil || artifacts != 0 {
		t.Fatalf("business artifacts escaped failed acceptance: %d %v", artifacts, err)
	}
}

func TestDevelopmentSettlementRollback(t *testing.T) {
	for _, phase := range []string{"plan", "binding", "artifact", "registration", "projection", "receipt"} {
		t.Run(phase, func(t *testing.T) {
			r, c := developmentSettlementFixture(t)
			ctx := context.Background()
			a := developmentApplication(t, r, c)
			before := developmentCounts(t, r)
			switch phase {
			case "plan":
				a.Plan.Required = []WorkID{a.Plan.Source}
			case "binding":
				a.Bindings = a.Bindings[1:]
			case "artifact":
				c.Outputs[0].Sources = []string{"missing"}
				a = developmentApplication(t, r, c)
			default:
				statements := map[string]string{
					"registration": "CREATE TRIGGER fail_expansion BEFORE INSERT ON flow_work_units BEGIN SELECT RAISE(ABORT,'crash before work registration'); END",
					"projection":   "CREATE TRIGGER fail_expansion BEFORE INSERT ON flow_work_progress BEGIN SELECT RAISE(ABORT,'crash before progress'); END",
					"receipt":      fmt.Sprintf("CREATE TRIGGER fail_expansion BEFORE INSERT ON flow_receipts WHEN NEW.command_id='%s' BEGIN SELECT RAISE(ABORT,'crash before commit'); END", c.CommandID),
				}
				if _, err := r.store.db.Exec(statements[phase]); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := r.SettleDevelopment(ctx, c, a); err == nil {
				t.Fatal("invalid expansion accepted")
			}
			assertDevelopmentObservationDelta(t, r, c, before)
			next, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: "goal-id", CommandID: "premature"})
			if err != nil || next.Request != nil {
				t.Fatalf("premature claim: %+v %v", next, err)
			}
		})
	}
}

func reopenDevelopmentDatabase(t *testing.T, r Root) Root {
	t.Helper()
	var sequence int
	var name, path string
	if err := r.store.db.QueryRow("PRAGMA database_list").Scan(&sequence, &name, &path); err != nil {
		t.Fatal(err)
	}
	if err := r.store.db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(context.Background(), fileDatabase(t, path))
	if err != nil {
		t.Fatal(err)
	}
	return reopened
}

func TestDevelopmentSettlementReplayAfterReopen(t *testing.T) {
	r, c := developmentSettlementFixture(t)
	ctx := context.Background()
	a := developmentApplication(t, r, c)
	first, err := r.SettleDevelopment(ctx, c, a)
	if err != nil {
		t.Fatal(err)
	}
	before := developmentCounts(t, r)
	reopened := reopenDevelopmentDatabase(t, r)
	r = reopened
	// A lost commit response is resolved even with no runtime and an obsolete plan.
	again, err := reopened.SettleDevelopment(ctx, c, a)
	if err != nil || !reflect.DeepEqual(first, again) {
		t.Fatalf("replay: %+v %v", again, err)
	}
	if after := developmentCounts(t, r); !reflect.DeepEqual(before, after) {
		t.Fatalf("duplicate writes: %v -> %v", before, after)
	}
	c.CommandID = "retransmit"
	again, err = reopened.SettleDevelopment(ctx, c, DevelopmentExpansionApplication{})
	if err != nil || !reflect.DeepEqual(first, again) {
		t.Fatalf("result replay: %+v %v", again, err)
	}
	after := developmentCounts(t, r)
	before[4]++
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("duplicate round/events: %v -> %v", before, after)
	}
	c.Outcome = "pass"
	if _, err = reopened.SettleDevelopment(ctx, c, a); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("conflicting result: %v", err)
	}
}

func TestDevelopmentSettlementRequiresAtomicBoundary(t *testing.T) {
	r, c := developmentSettlementFixture(t)
	before := developmentCounts(t, r)
	if _, err := r.Settle(context.Background(), c); !errors.Is(err, ErrDevelopmentExpansion) {
		t.Fatalf("plain settlement: %v", err)
	}
	assertDevelopmentObservationDelta(t, r, c, before)
	a := developmentApplication(t, r, c)
	a.Plan.WorkflowRun += "/foreign"
	if _, err := r.SettleDevelopment(context.Background(), c, a); !errors.Is(err, ErrStaleRun) {
		t.Fatalf("foreign workflow authority: %v", err)
	}
}

func TestDevelopmentSettlementDoesNotCompleteBeforePublication(t *testing.T) {
	for _, outcome := range []string{"pass", "changes_requested"} {
		t.Run(outcome, func(t *testing.T) {
			r, c := startDevelopmentSettlement(t, developmentSettlementBundle())
			ctx := context.Background()
			c.Outcome = outcome
			setReviewFixtureVerdict(&c)
			bindPassingReviewFixture(t, r, &c)
			a := developmentApplication(t, r, c)
			if _, err := r.SettleDevelopment(ctx, c, a); err != nil {
				t.Fatal(err)
			}
			var state string
			if err := r.store.db.QueryRow("SELECT state FROM flow_tasks WHERE id='task-id'").Scan(&state); err != nil || state == "succeeded" || state == "failed" {
				t.Fatalf("task: %s %v", state, err)
			}
			historical, err := r.QueryBundle(ctx, c.Project, "goal-id", 1)
			if err != nil || len(historical.Tasks[0].Workflow.Units) != len(developmentSettlementBundle().Tasks[0].Workflow.Units) {
				t.Fatalf("history: %+v %v", historical, err)
			}
			if outcome == "pass" {
				claim, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: "goal-id", CommandID: "publish-attempt"})
				if err != nil || claim.Request == nil || claim.Request.Integration == nil {
					t.Fatalf("publish: %+v %s %v", claim, state, err)
				}
				assertFixtureAuthoredWork(t, r, *claim.Request, WorkID(DevelopmentPublish))
			}
		})
	}
}
