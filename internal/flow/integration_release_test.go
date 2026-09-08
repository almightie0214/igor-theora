package flow

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func conflictReleaseCommand(t *testing.T, r Root) SettleIntegrationReservationCommand {
	t.Helper()
	ns, err := r.QueryIntegrationConflicts(context.Background(), "p", false)
	if err != nil || len(ns) != 1 {
		t.Fatal(ns, err)
	}
	n := ns[0]
	return SettleIntegrationReservationCommand{Project: n.Project, CommandID: "release", Reservation: n.Reservation, ExpectedRevision: n.Revision, SourceRun: n.RunID}
}

func TestIntegrationReleaseUnknownScopeAndRollback(t *testing.T) {
	for _, scope := range []ExecutionResources{{}, {EffectKeys: []string{"repo:refs/heads/main"}}, {EffectKeys: []string{"private-checkout"}}} {
		t.Run(fmt.Sprint(scope), func(t *testing.T) {
			r, c := conflictFixture(t, true)
			if len(scope.EffectKeys) > 0 {
				if _, err := r.store.db.Exec("INSERT INTO flow_execution_resources(project,run_id,resources) VALUES(?,?,?) ON CONFLICT(project,run_id) DO UPDATE SET resources=excluded.resources", c.Project, c.RunID, canonicalJSON(scope)); err != nil {
					t.Fatal(err)
				}
			}
			settleConflict(t, r, c)
			command := conflictReleaseCommand(t, r)
			assertIntegrationReleaseRollback(t, r, command)
			out, err := r.SettleIntegrationReservation(context.Background(), command)
			want := len(scope.EffectKeys) > 0 && scope.EffectKeys[0] == "private-checkout"
			if err != nil || out.Released != want || len(out.Quarantined) != 1 || out.TargetQuarantined == want {
				t.Fatal(out, err)
			}
			var count int
			if err := r.store.db.QueryRow("SELECT count(*) FROM flow_slots WHERE run_id=? AND state='quarantined'", c.RunID).Scan(&count); err != nil || count != 1 {
				t.Fatal(count, err)
			}
			integrationReady(t, r, "sibling", "repo:refs/heads/main", 0)
			next, err := r.Claim(context.Background(), ClaimCommand{Project: "sibling", Goal: "goal-id", CommandID: "sibling", Resources: map[NodeID]ExecutionResources{NodeID(DevelopmentPrepare): {EffectKeys: []string{"private-checkout"}}}})
			if err != nil || next.Request != nil {
				t.Fatal("unknown resource reused", next, err)
			}
			next, err = r.Claim(context.Background(), ClaimCommand{Project: "sibling", Goal: "goal-id", CommandID: "independent", Resources: map[NodeID]ExecutionResources{NodeID(DevelopmentPrepare): {EffectKeys: []string{"independent"}}}})
			if err != nil || (next.Request != nil) != want {
				t.Fatal(next, err)
			}
		})
	}
}

func assertIntegrationReleaseRollback(t *testing.T, r Root, command SettleIntegrationReservationCommand) {
	t.Helper()
	if _, err := r.store.db.Exec(`CREATE TRIGGER fail_release BEFORE INSERT ON flow_receipts WHEN NEW.command_id='release' BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SettleIntegrationReservation(context.Background(), command); err == nil {
		t.Fatal("missing rollback")
	}
	queue, err := r.QueryIntegrationQueue(context.Background(), "repo:refs/heads/main")
	if err != nil || !queue[0].Reserved {
		t.Fatal(queue, err)
	}
	if _, err := r.store.db.Exec("DROP TRIGGER fail_release"); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrationReleaseConflictAllowsIndependentTask(t *testing.T) {
	r, c := conflictFixture(t, false)
	settleConflict(t, r, c)
	command := conflictReleaseCommand(t, r)
	out, err := r.SettleIntegrationReservation(context.Background(), command)
	if err != nil || !out.Released {
		t.Fatal(out, err)
	}
	r = reopenDevelopmentDatabase(t, r)
	replay, err := r.SettleIntegrationReservation(context.Background(), command)
	if err != nil || !replay.Released {
		t.Fatal(replay, err)
	}
	if err := r.Initialize(context.Background(), RuntimePolicy{Capacity: 8, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	integrationReady(t, r, "sibling", "repo:refs/heads/main", 0)
	next, err := r.Claim(context.Background(), ClaimCommand{Project: "sibling", Goal: "goal-id", CommandID: "next"})
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	runtime, err := r.QueryRuntime(context.Background(), "p", "goal-id")
	if err != nil || runtime.Tasks["task-id"] == TaskSucceeded {
		t.Fatal(runtime, err)
	}
}
