package flow

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestCallWaitRestartAtProjectCapacity(t *testing.T) {
	for _, projectClaim := range []bool{false, true} {
		t.Run(map[bool]string{false: "goal", true: "project"}[projectClaim], func(t *testing.T) {
			ctx := context.Background()
			r, original, db, runtime := callWaitFixture(t)
			limits := ExecutionLimits{Concurrency: 1}
			caller := ExecutionPolicyCaller{Project: original.Project, Principal: "operator", Operator: true, AuthorityRevision: "limit", CrewCeiling: limits, ProjectCeiling: limits}
			if _, err := r.UpdateExecutionPolicy(ctx, caller, UpdateExecutionPolicyCommand{Project: original.Project, CommandID: "limit-to-occupancy", ExpectedRevision: 1, Limits: limits, Reason: "one existing slot"}); err != nil {
				t.Fatal(err)
			}
			reopened, err := Open(ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			if err := reopened.Initialize(ctx, runtime); err != nil {
				t.Fatal(err)
			}
			claim := func(command string) (ClaimReceipt, error) {
				if projectClaim {
					return reopened.ClaimProject(ctx, ProjectClaimCommand{Project: original.Project, CommandID: command})
				}
				return reopened.Claim(ctx, ClaimCommand{Project: original.Project, Goal: original.Goal, CommandID: command})
			}
			resumed, err := claim("resume-at-capacity")
			assertResumedIdentity(t, original, resumed, err)
			assertTransferredClaim(t, original, *resumed.Request)
			if !reflect.DeepEqual(original.ExecutionPolicy, resumed.Request.ExecutionPolicy) || !reflect.DeepEqual(original.Resources, resumed.Request.Resources) {
				t.Fatal("transfer replaced the original policy or resources")
			}
			if _, err := reopened.ReadClaimMaterial(ctx, original); !errors.Is(err, ErrStaleRun) {
				t.Fatal("old writer admitted", err)
			}
			next, err := claim("fresh-at-capacity")
			if err != nil || next.Request != nil || next.Reason != "capacity_wait" {
				t.Fatal("capacity fence for fresh claims lost", next, err)
			}
			var runs, slots int
			if err := db.QueryRow(`SELECT (SELECT count(*) FROM flow_runs), (SELECT count(*) FROM flow_slots)`).Scan(&runs, &slots); err != nil || runs != 1 || slots != 1 {
				t.Fatal("transfer added a Run or slot", runs, slots, err)
			}
		})
	}
}

func TestCallWaitRestartKeepsRunAndFencesOldClaim(t *testing.T) {
	ctx := context.Background()
	_, q, db, policy := callWaitFixture(t)
	b := validBundle()
	reopened, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.Initialize(ctx, policy); err != nil {
		t.Fatal(err)
	}
	next, err := reopened.ClaimProject(ctx, ProjectClaimCommand{Project: b.Project, CommandID: "resumed"})
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	resumed := *next.Request
	assertTransferredClaim(t, q, resumed)
	duplicate, duplicateErr := reopened.ClaimProject(ctx, ProjectClaimCommand{Project: b.Project, CommandID: "duplicate-resume"})
	if duplicateErr != nil || duplicate.Request != nil && duplicate.Request.RunID == q.RunID {
		t.Fatal("live owner replaced", duplicate, duplicateErr)
	}
	if _, err := reopened.ReadClaimMaterial(ctx, resumed); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.ReadClaimMaterial(ctx, q); !errors.Is(err, ErrStaleRun) {
		t.Fatal("old writer admitted", err)
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM flow_runs WHERE project=?`, b.Project).Scan(&count); err != nil || count != 1 {
		t.Fatal("created replacement Run", count, err)
	}
}

func TestAdmissionWorkIncludesResumableOwner(t *testing.T) {
	ctx := context.Background()
	_, original, db, policy := callWaitFixture(t)
	reopened, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err = reopened.Initialize(ctx, policy); err != nil {
		t.Fatal(err)
	}
	work, err := reopened.QueryAdmissionWork(ctx, original.Project)
	if err != nil || len(work) != 1 || work[0].Request.RunID != original.RunID || !work[0].Request.ResumeExisting {
		t.Fatal("resumable owner was not prepared", work, err)
	}
	claim, err := reopened.ClaimProject(ctx, ProjectClaimCommand{Project: original.Project, CommandID: "prepared-resume", ExpectedWork: expectedAdmissionWork(work)})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	assertTransferredClaim(t, original, *claim.Request)
}

func TestPreparedClaimRejectsOwnerThatExpiresAfterPreparation(t *testing.T) {
	ctx := context.Background()
	r, original, _, _ := callWaitFixture(t)
	work, err := r.QueryAdmissionWork(ctx, original.Project)
	if err != nil || len(work) != 0 {
		t.Fatal("live owner appeared in preparation", work, err)
	}
	r.store.runtime.deadlines[original.RunID] = time.Now().Add(-time.Second)
	command := ProjectClaimCommand{Project: original.Project, CommandID: "expired-after-preparation", ExpectedWork: expectedAdmissionWork(work)}
	if _, err = r.ClaimProject(ctx, command); !errors.Is(err, ErrWorkRequirementStale) {
		t.Fatal("newly resumable owner bypassed preparation", err)
	}
	work, err = r.QueryAdmissionWork(ctx, original.Project)
	if err != nil || len(work) != 1 || !work[0].Request.ResumeExisting {
		t.Fatal("fresh preparation did not include expired owner", work, err)
	}
	command.CommandID, command.ExpectedWork = "prepared-expired-owner", expectedAdmissionWork(work)
	claim, err := r.ClaimProject(ctx, command)
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	if claim.Request.RunID != original.RunID || claim.Request.Ordinal != original.Ordinal || claim.Request.ClaimToken == original.ClaimToken || !claim.Request.ResumeExisting {
		t.Fatal("expired owner was not transferred", claim.Request)
	}
}

func TestCallWaitFullCapacityHonorsStopConditions(t *testing.T) {
	for _, name := range []string{"goal-paused", "project-paused", "goal-zero-budget", "project-zero-budget"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			r, original, db, runtime := callWaitFixture(t)
			limits := ExecutionLimits{Concurrency: 1}
			paused := name == "goal-paused" || name == "project-paused"
			if !paused {
				limits.Budget.InputTokens = policyValue(0)
			}
			caller := ExecutionPolicyCaller{Project: original.Project, Principal: "operator", Operator: true, AuthorityRevision: "limit", CrewCeiling: limits, ProjectCeiling: limits}
			_, err := r.UpdateExecutionPolicy(ctx, caller, UpdateExecutionPolicyCommand{Project: original.Project, CommandID: "limit", ExpectedRevision: 1, Limits: limits, Reason: "stop condition"})
			if err != nil {
				t.Fatal(err)
			}
			want := "execution_budget_exhausted"
			if paused {
				want = "execution_paused"
				_, err = r.SetExecutionPaused(ctx, caller, SetExecutionPausedCommand{Project: original.Project, CommandID: "pause", ExpectedScopeRevision: original.ScopeRevision, Paused: true, Reason: "user pause"})
				if err != nil {
					t.Fatal(err)
				}
			}
			reopened, err := Open(ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			if err = reopened.Initialize(ctx, runtime); err != nil {
				t.Fatal(err)
			}
			var next ClaimReceipt
			if name == "project-paused" || name == "project-zero-budget" {
				next, err = reopened.ClaimProject(ctx, ProjectClaimCommand{Project: original.Project, CommandID: "blocked-transfer"})
			} else {
				next, err = reopened.Claim(ctx, ClaimCommand{Project: original.Project, Goal: original.Goal, CommandID: "blocked-transfer"})
			}
			if err != nil || next.Request != nil || next.Reason != want {
				t.Fatal("stop condition bypassed", next, err)
			}
		})
	}
}

func callWaitFixture(t *testing.T) (Root, ExecutionRequest, *sql.DB, RuntimePolicy) {
	t.Helper()
	ctx := context.Background()
	db := fileDatabase(t, storePath(t))
	r, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	policy := RuntimePolicy{Capacity: 2, LeaseDuration: time.Minute}
	if err := r.Initialize(ctx, policy); err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	claim, err := r.ClaimProject(ctx, ProjectClaimCommand{Project: b.Project, CommandID: "first"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	return r, q, db, policy
}

func assertTransferredClaim(t *testing.T, q, resumed ExecutionRequest) {
	t.Helper()
	if resumed.RunID != q.RunID || resumed.Ordinal != q.Ordinal || !resumed.ResumeExisting || resumed.ClaimToken == q.ClaimToken || resumed.Epoch == q.Epoch {
		t.Fatal("same Run transfer failed", resumed)
	}
}

func assertResumedIdentity(t *testing.T, old ExecutionRequest, next ClaimReceipt, err error) {
	t.Helper()
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	q := next.Request
	if q.RunID != old.RunID || q.Ordinal != old.Ordinal || q.ClaimToken == old.ClaimToken || !q.ResumeExisting {
		t.Fatal("same execution identity lost", q)
	}
}
