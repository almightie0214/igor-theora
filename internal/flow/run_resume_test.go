package flow

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestCallWaitRestartCreatesNewExecution(t *testing.T) {
	for _, projectClaim := range []bool{false, true} {
		t.Run(map[bool]string{false: "goal", true: "project"}[projectClaim], func(t *testing.T) {
			ctx := context.Background()
			_, original, db, runtime := callWaitFixture(t)
			reopened, err := Open(ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			if err := reopened.Initialize(ctx, runtime); err != nil {
				t.Fatal(err)
			}
			approveClaimFixture(t, reopened, original.Project)
			claim := func(command string) (ClaimReceipt, error) {
				if projectClaim {
					return reopened.ClaimProject(ctx, ProjectClaimCommand{Project: original.Project, CommandID: command})
				}
				return reopened.Claim(ctx, ClaimCommand{Project: original.Project, Goal: original.Goal, CommandID: command})
			}
			resumed, err := claim("resume-at-capacity")
			assertResumedIdentity(t, original, resumed, err)
			assertTransferredClaim(t, original, *resumed.Request)
			if !reflect.DeepEqual(original.Resources, resumed.Request.Resources) {
				t.Fatal("transfer replaced the original resources")
			}
			if _, err := reopened.ReadClaimMaterial(ctx, original); !errors.Is(err, ErrStaleRun) {
				t.Fatal("old writer admitted", err)
			}
			next, err := claim("fresh-after-transfer")
			if err != nil || next.Request != nil || next.Reason != "waiting_dependency" {
				t.Fatal("duplicate NodeRun admitted", next, err)
			}
			var runs, slots int
			if err := db.QueryRow(`SELECT (SELECT count(*) FROM flow_execution_records), (SELECT count(*) FROM flow_work_progress WHERE state='running')`).Scan(&runs, &slots); err != nil || runs != 2 || slots != 1 {
				t.Fatal("recovery did not preserve old history and one active execution", runs, slots, err)
			}
		})
	}
}

func TestCallWaitRestartPreservesHistoryAndFencesOldExecution(t *testing.T) {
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
	approveClaimFixture(t, reopened, q.Project)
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
	if err := db.QueryRow(`SELECT count(*) FROM flow_execution_records WHERE project=?`, b.Project).Scan(&count); err != nil || count != 2 {
		t.Fatal("replacement lost immutable history", count, err)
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
	if err != nil || len(work) != 1 || work[0].Request.RunID != "" {
		t.Fatal("recovery preparation prematurely minted an execution", work, err)
	}
	claim, err := reopened.ClaimProject(ctx, ProjectClaimCommand{Project: original.Project, CommandID: "prepared-resume", ExpectedWork: expectedAdmissionWork(work)})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	assertTransferredClaim(t, original, *claim.Request)
}

func TestElapsedTimeCannotReplacePreparedLiveOwner(t *testing.T) {
	ctx := context.Background()
	r, original, _, _ := callWaitFixture(t)
	work, err := r.QueryAdmissionWork(ctx, original.Project)
	if err != nil || len(work) != 0 {
		t.Fatal("live owner appeared in preparation", work, err)
	}
	r.store.runtime.policy.Now = func() time.Time { return time.Now().Add(24*time.Hour) }
	command := ProjectClaimCommand{Project: original.Project, CommandID: "expired-after-preparation", ExpectedWork: expectedAdmissionWork(work)}
	if got, err := r.ClaimProject(ctx, command); err != nil || got.Request != nil {
		t.Fatal("elapsed time replaced live owner", got, err)
	}
	work, err = r.QueryAdmissionWork(ctx, original.Project)
	if err != nil || len(work) != 0 {
		t.Fatal("live owner became preparation work", work, err)
	}
	command.CommandID, command.ExpectedWork = "prepared-expired-owner", expectedAdmissionWork(work)
	claim, err := r.ClaimProject(ctx, command)
	if err != nil || claim.Request != nil {
		t.Fatal(claim, err)
	}
	if err := r.WithExecutionClaim(ctx, ExecutionClaim{Project:original.Project,RunID:original.RunID},func()error{return nil});err!=nil {
		t.Fatal("live owner lost authority with elapsed time",err)
	}
}

func TestCallWaitTransferHonorsStopConditions(t *testing.T) {
	for _, name := range []string{"goal-paused", "project-paused"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			r, original, db, runtime := callWaitFixture(t)
			caller := ExecutionControlCaller{Project: original.Project, Principal: "operator", Operator: true, AuthorityRevision: "limit"}
			_, err := r.SetExecutionPaused(ctx, caller, SetExecutionPausedCommand{Project: original.Project, CommandID: "pause", ExpectedScopeRevision: original.ScopeRevision, Paused: true, Reason: "user pause"})
			if err != nil {
				t.Fatal(err)
			}
			reopened, err := Open(ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			if err = reopened.Initialize(ctx, runtime); err != nil {
				t.Fatal(err)
			}
			var next ClaimReceipt
			if name == "project-paused" {
				next, err = reopened.ClaimProject(ctx, ProjectClaimCommand{Project: original.Project, CommandID: "blocked-transfer"})
			} else {
				next, err = reopened.Claim(ctx, ClaimCommand{Project: original.Project, Goal: original.Goal, CommandID: "blocked-transfer"})
			}
			if err != nil || next.Request != nil || next.Reason != "execution_paused" {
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
	policy := RuntimePolicy{}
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
	if resumed.RunID == q.RunID || resumed.Project != q.Project || resumed.WorkflowRun != q.WorkflowRun || resumed.WorkUnit != q.WorkUnit {
		t.Fatal("recovery did not create a new execution in the original workflow", resumed)
	}
}

func assertResumedIdentity(t *testing.T, old ExecutionRequest, next ClaimReceipt, err error) {
	t.Helper()
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	q := next.Request
	if q.RunID == old.RunID || q.Project != old.Project || q.WorkflowRun != old.WorkflowRun || q.WorkUnit != old.WorkUnit {
		t.Fatal("recovery identity or workflow lineage is incorrect", q)
	}
}
