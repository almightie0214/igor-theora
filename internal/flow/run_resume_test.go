package flow

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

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
