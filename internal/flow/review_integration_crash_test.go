package flow

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestReviewIntegrationProcessCrash(t *testing.T) {
	for _, phase := range []string{"before", "after"} {
		t.Run(phase, func(t *testing.T) {
			r, c := integrationReviewFixture(t)
			a := developmentApplication(t, r, c)
			if _, err := r.ObserveExecution(t.Context(), c); err != nil {
				t.Fatal(err)
			}
			before := developmentCounts(t, r)
			r = crashReviewSettlement(t, r, c, a, phase)
			if phase == "before" {
				if !reflect.DeepEqual(before, developmentCounts(t, r)) {
					t.Fatal("process crash retained partial Review/readiness")
				}
				var state string
				if err := r.store.db.QueryRow("SELECT state FROM flow_execution_records WHERE id=?", c.RunID).Scan(&state); err != nil || state != "observed" {
					t.Fatal(state, err)
				}
				return
			}
			receipt, err := r.SettleDevelopment(context.Background(), c, a)
			if err != nil || receipt.Readiness == nil || receipt.Readiness.Inputs["review"].ProducerRun != c.RunID {
				t.Fatal("lost response did not retain readiness", receipt, err)
			}
			if err := r.Initialize(context.Background(), RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
				t.Fatal(err)
			}
			approveClaimFixture(t, r, c.Project)
			q := readinessRetryClaim(t, r, "reopened-publish", receipt.Readiness.Command.WorkUnit)
			admission, err := r.AdmitIntegration(context.Background(), AdmitIntegrationCommand{CommandID: "reopened-intent", Request: q, Candidate: *c.ReviewIntegration})
			if err != nil || !admission.MutationAllowed {
				t.Fatal(admission, err)
			}
		})
	}
}

func crashReviewSettlement(t *testing.T, r Root, c SettleCommand, a DevelopmentExpansionApplication, phase string) Root {
	t.Helper()
	var sequence int
	var name, path string
	if err := r.store.db.QueryRow("PRAGMA database_list").Scan(&sequence, &name, &path); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(t.TempDir(), "review-crash.json")
	if err := os.WriteFile(input, canonicalJSON(developmentCrashInput{path, c, a}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.store.db.Close(); err != nil {
		t.Fatal(err)
	}
	// Reuse the existing transaction fault subprocess; it exits without Close or
	// Rollback immediately before/after commit, with the original owner's fence.
	command := exec.Command(os.Args[0], "-test.run=^TestDevelopmentSettlementProcessCrash$")
	command.Env = append(os.Environ(), "FLOW_EXPANSION_CRASH_INPUT="+input, "FLOW_EXPANSION_CRASH_PHASE="+phase)
	output, err := command.CombinedOutput()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 73 {
		t.Fatalf("child did not reach crash: %v %s", err, output)
	}
	reopened, err := Open(context.Background(), fileDatabase(t, path))
	if err != nil {
		t.Fatal(err)
	}
	return reopened
}
