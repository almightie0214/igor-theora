package flow

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"
)

func confirmationFixture(t *testing.T) (Root, ConfirmIntegrationCommand) {
	t.Helper()
	r, c := integrationPublishFixture(t)
	return r, admitConfirmationFixture(t, r, c)
}

func admitConfirmationFixture(t *testing.T, r Root, c AdmitIntegrationCommand) ConfirmIntegrationCommand {
	t.Helper()
	a, err := r.AdmitIntegration(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	i := a.Intent
	return ConfirmIntegrationCommand{Project: c.Request.Project, CommandID: "confirm", Evidence: IntegrationConfirmationEvidence{Intent: i.Identity, Reservation: i.Reservation, RunID: i.Request.RunID, Epoch: i.Request.Epoch, ClaimToken: i.Request.ClaimToken, Binding: i.Candidate.Binding, IntegrationGitTargetKey: i.Candidate.IntegrationGitTargetKey, IntegrationBranchRef: i.Candidate.IntegrationBranchRef, ObservedHead: i.Candidate.Binding.Commit}}
}

func TestIntegrationConfirmationCompletesAndClaimsOnce(t *testing.T) {
	r, c := confirmationFixture(t)
	ctx := context.Background()
	before, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: "goal-id", CommandID: "before"})
	if err != nil || before.Request != nil {
		t.Fatal(before, err)
	}
	out, err := r.ConfirmIntegration(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	assertConfirmationState(t, r, c)
	r = reopenDevelopmentDatabase(t, r)
	for _, id := range []string{c.CommandID, "duplicate"} {
		c.CommandID = id
		replay, err := r.ConfirmIntegration(ctx, c)
		if err != nil || !reflect.DeepEqual(out, replay) {
			t.Fatal(replay, err)
		}
	}
	if err := r.Initialize(ctx, RuntimePolicy{Capacity: 4, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	next, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: "goal-id", CommandID: "next"})
	if err != nil || next.Request == nil || next.Request.Task != "downstream" {
		t.Fatal(next, err)
	}
	again, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: "goal-id", CommandID: "next-again"})
	if err != nil || again.Request != nil {
		t.Fatal(again, err)
	}
}

func assertConfirmationState(t *testing.T, r Root, c ConfirmIntegrationCommand) {
	t.Helper()
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_tasks WHERE project=? AND id='task-id'", c.Project).Scan(&state); err != nil || state != "succeeded" {
		t.Fatal(state, err)
	}
	i, err := r.QueryIntegrationIntent(context.Background(), c.Project, c.Evidence.Intent)
	if err != nil || i.State != "ref_confirmed" {
		t.Fatal(i, err)
	}
	var reserved bool
	if err := r.store.db.QueryRow("SELECT reserved FROM flow_integration_queue WHERE identity=?", c.Evidence.Reservation).Scan(&reserved); err != nil || reserved {
		t.Fatal(reserved, err)
	}
}

func TestIntegrationConfirmationAfterRecoveryPreservesRun(t *testing.T) {
	r, c := confirmationFixture(t)
	r = reopenDevelopmentDatabase(t, r)
	if err := r.Initialize(context.Background(), RuntimePolicy{Capacity: 4, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmIntegration(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	assertConfirmationState(t, r, c)
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_runs WHERE project=? AND id=?", c.Project, c.Evidence.RunID).Scan(&state); err != nil || state != "interrupted" {
		t.Fatal(state, err)
	}
}

func TestIntegrationConfirmationNoopAndConcurrentReplay(t *testing.T) {
	binding := reviewFixtureBinding()
	binding.Head = binding.Commit
	r, admission := integrationPublishBindingFixture(t, 3, binding)
	c := admitConfirmationFixture(t, r, admission)
	var wg sync.WaitGroup
	for j := 0; j < 8; j++ {
		wg.Add(1)
		go func(j int) {
			defer wg.Done()
			copy := c
			copy.CommandID = fmt.Sprintf("confirmation-%d", j)
			if _, err := r.ConfirmIntegration(context.Background(), copy); err != nil {
				t.Error(err)
			}
		}(j)
	}
	wg.Wait()
	assertConfirmationState(t, r, c)
	var count int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_integration_settlements").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestIntegrationConfirmationRollback(t *testing.T) {
	r, c := confirmationFixture(t)
	if _, err := r.store.db.Exec("CREATE TRIGGER fail_confirmation BEFORE INSERT ON flow_receipts WHEN NEW.command_id='confirm' BEGIN SELECT RAISE(ABORT,'crash'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmIntegration(context.Background(), c); err == nil {
		t.Fatal("expected rollback")
	}
	i, err := r.QueryIntegrationIntent(context.Background(), c.Project, c.Evidence.Intent)
	if err != nil || i.State != "unknown" {
		t.Fatal(i, err)
	}
	var count int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_artifacts WHERE project=? AND producer_run_id=?", c.Project, c.Evidence.RunID).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial publication artifact", count, err)
	}
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_integration_releases WHERE reservation=?", c.Evidence.Reservation).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial target release", count, err)
	}
	claim, err := r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: "goal-id", CommandID: "after-rollback"})
	if err != nil || claim.Request != nil {
		t.Fatal("partial dependent readiness", claim, err)
	}
	if _, err := r.store.db.Exec("DROP TRIGGER fail_confirmation"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmIntegration(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	assertConfirmationState(t, r, c)
}
