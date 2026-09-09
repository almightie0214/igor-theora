package flow

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func controlFixture(t *testing.T) (Root, GoalBundle, ExecutionPolicyCaller, SetExecutionPausedCommand) {
	t.Helper()
	r, b := previewFixture(t)
	ctx := context.Background()
	caller, policy := policyFixture()
	if _, err := r.UpdateExecutionPolicy(ctx, caller, policy); err != nil {
		t.Fatal(err)
	}
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
	if _, err := r.ApproveExecutionScope(ctx, scopeApprovalDraft(t, r, request, "approve")); err != nil {
		t.Fatal(err)
	}
	return r, b, caller, SetExecutionPausedCommand{Project: b.Project, CommandID: "pause", ExpectedScopeRevision: 1, Paused: true, Reason: "operator pause"}
}

func TestExecutionControlPauseFencesClaim(t *testing.T) {
	r, b, caller, c := controlFixture(t)
	ctx := context.Background()
	receipt, err := r.SetExecutionPaused(ctx, caller, c)
	if err != nil || !receipt.Paused || receipt.Revision != 1 {
		t.Fatal(receipt, err)
	}
	claimCommand := ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "blocked"}
	claim, err := r.Claim(ctx, claimCommand)
	if err != nil || claim.Request != nil || claim.Reason != "execution_paused" {
		t.Fatal(claim, err)
	}
	resume := c
	resume.CommandID, resume.ExpectedRevision, resume.Paused = "resume", 1, false
	receipt, err = r.SetExecutionPaused(ctx, caller, resume)
	if err != nil || receipt.Paused || receipt.PolicyRevision != 1 {
		t.Fatal(receipt, err)
	}
	assertControlClaimReplays(t, r, caller, c, claimCommand)
}

func assertControlClaimReplays(t *testing.T, r Root, caller ExecutionPolicyCaller, c SetExecutionPausedCommand, claimCommand ClaimCommand) {
	t.Helper()
	ctx := context.Background()
	replay, err := r.Claim(ctx, claimCommand)
	if err != nil || !replay.Replayed || replay.Request != nil || replay.Reason != "execution_paused" {
		t.Fatal(replay, err)
	}
	claimCommand.CommandID = "fresh"
	claim, err := r.Claim(ctx, claimCommand)
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	again, err := r.SetExecutionPaused(ctx, caller, c)
	if err != nil || !again.Paused || again.Revision != 1 {
		t.Fatal(again, err)
	}
	current, err := r.QueryExecutionControl(ctx, caller, c.Project)
	if err != nil || current.Control.Paused || current.Control.Revision != 2 {
		t.Fatal(current, err)
	}
}

func TestExecutionControlValidationAndRollback(t *testing.T) {
	r, _, caller, c := controlFixture(t)
	ctx := context.Background()
	badCaller := caller
	badCaller.Operator = false
	if _, err := r.SetExecutionPaused(ctx, badCaller, c); !errors.Is(err, ErrExecutionPolicyAuthority) {
		t.Fatal(err)
	}
	if _, err := r.QueryExecutionControl(ctx, badCaller, c.Project); !errors.Is(err, ErrExecutionPolicyAuthority) {
		t.Fatal(err)
	}
	for _, mutate := range []func(*SetExecutionPausedCommand){
		func(c *SetExecutionPausedCommand) { c.ExpectedRevision = 1 },
		func(c *SetExecutionPausedCommand) { c.ExpectedScopeRevision = 0 },
		func(c *SetExecutionPausedCommand) { c.Reason = "" },
		func(c *SetExecutionPausedCommand) { c.Reason = "\xff" },
	} {
		bad := c
		mutate(&bad)
		if _, err := r.SetExecutionPaused(ctx, caller, bad); err == nil {
			t.Fatal("invalid control accepted", bad)
		}
	}
}

func TestExecutionControlAtomicRollbackAndReplay(t *testing.T) {
	r, _, caller, c := controlFixture(t)
	ctx := context.Background()
	if _, err := r.store.db.Exec(`CREATE TRIGGER reject_control BEFORE INSERT ON flow_execution_controls BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	before := queryCounts(t, r)
	if _, err := r.SetExecutionPaused(ctx, caller, c); err == nil {
		t.Fatal("injected transaction succeeded")
	}
	q, err := r.QueryExecutionControl(ctx, caller, c.Project)
	if err != nil || q.Control.Revision != 0 || before != queryCounts(t, r) {
		t.Fatal(q, err)
	}
	if _, err = r.store.db.Exec(`DROP TRIGGER reject_control`); err != nil {
		t.Fatal(err)
	}
	first, err := r.SetExecutionPaused(ctx, caller, c)
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.SetExecutionPaused(ctx, caller, c)
	if err != nil || !reflect.DeepEqual(first, again) {
		t.Fatal(again, err)
	}
	c.Paused = false
	if _, err = r.SetExecutionPaused(ctx, caller, c); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal(err)
	}
	r.Shutdown()
	if _, err = r.QueryExecutionControl(ctx, caller, c.Project); !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatal(err)
	}
}

func TestExecutionControlResumeRequiresCurrentApproval(t *testing.T) {
	for _, missing := range []string{"scope", "policy", "budget", "authority"} {
		t.Run(missing, func(t *testing.T) {
			r, b := previewFixture(t)
			ctx := context.Background()
			caller, policy := policyFixture()
			c := SetExecutionPausedCommand{Project: b.Project, CommandID: "pause", Paused: true, Reason: "pause"}
			if _, err := r.SetExecutionPaused(ctx, caller, c); err != nil {
				t.Fatal(err)
			}
			if missing != "scope" {
				request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
				if _, err := r.ApproveExecutionScope(ctx, scopeApprovalDraft(t, r, request, "approve")); err != nil {
					t.Fatal(err)
				}
				c.ExpectedScopeRevision = 1
			}
			if missing != "policy" {
				if missing == "budget" {
					policy.Limits.Budget.InputTokens = policyValue(0)
				}
				if _, err := r.UpdateExecutionPolicy(ctx, caller, policy); err != nil {
					t.Fatal(err)
				}
			}
			if missing == "authority" {
				caller.CrewCeiling.Concurrency = 1
			}
			c.CommandID, c.ExpectedRevision, c.Paused = "resume", 1, false
			if _, err := r.SetExecutionPaused(ctx, caller, c); err == nil {
				t.Fatal("unsafe resume accepted")
			}
			q, err := r.QueryExecutionControl(ctx, caller, b.Project)
			if err != nil || !q.Control.Paused || q.Control.Revision != 1 {
				t.Fatal(q, err)
			}
		})
	}
}

func TestExecutionControlPreviewAndScopeReplacement(t *testing.T) {
	r, b, caller, c := controlFixture(t)
	ctx := context.Background()
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
	old := scopeApprovalDraft(t, r, request, "stale-approval")
	if _, err := r.SetExecutionPaused(ctx, caller, c); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ApproveExecutionScope(ctx, old); !errors.Is(err, ErrScopePreviewStale) {
		t.Fatal(err)
	}
	p, err := r.PreviewExecutionScope(ctx, request)
	if err != nil || !p.Control.Paused || len(p.ClaimCandidates) != 0 || p.CandidateDigest == old.PreviewDigest {
		t.Fatal(p, err)
	}
	if _, err = r.ApproveExecutionScope(ctx, scopeApprovalDraft(t, r, request, "replace")); err != nil {
		t.Fatal(err)
	}
	q, err := r.QueryExecutionControl(ctx, caller, b.Project)
	if err != nil || !q.Control.Paused || q.ScopeRevision != 2 {
		t.Fatal(q, err)
	}
	c.CommandID, c.ExpectedRevision, c.Paused = "resume", 1, false
	if _, err = r.SetExecutionPaused(ctx, caller, c); !errors.Is(err, ErrExecutionControlStale) {
		t.Fatal(err)
	}
	c.ExpectedScopeRevision = 2
	if _, err = r.SetExecutionPaused(ctx, caller, c); err != nil {
		t.Fatal(err)
	}
}
