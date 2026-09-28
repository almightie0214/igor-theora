package flow

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestScopePreviewProjectPolicyPreservesOtherReasons(t *testing.T) {
	r, b, other := projectTwoGoals(t)
	resources := ExecutionResources{EffectKeys: []string{"shared"}}
	claim, err := r.Claim(context.Background(), ClaimCommand{Project: b.Project, Goal: other.ID, CommandID: "resource-owner", Resources: map[NodeID]ExecutionResources{"other-node": resources}})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	previewPolicy(t, r, ExecutionLimits{Budget: ExecutionBudget{InputTokens: policyValue(0)}})
	caller, _ := policyFixture()
	if _, err = r.SetExecutionPaused(context.Background(), caller, SetExecutionPausedCommand{Project: b.Project, CommandID: "pause", ExpectedScopeRevision: 1, Paused: true, Reason: "drain"}); err != nil {
		t.Fatal(err)
	}
	request := ScopePreviewRequest{Project: b.Project, Selection: scopeUntil(DecisionSnapshot{Bundle: b}, "d"), Resources: map[GoalID]map[NodeID]ExecutionResources{b.ID: {"a": resources}}}
	p := assertPreviewPolicyWait(t, r, request, "execution_budget_exhausted")
	if !hasReason(p.Nodes[0].Reasons, "resource_wait") || !hasReason(p.Nodes[0].Reasons, "execution_paused") || p.Nodes[1].DependencyReady || len(p.Nodes[1].Reasons) < 3 {
		t.Fatal("policy hid pause/resource/dependency evidence", p.Nodes)
	}
	approveUntil(t, r, b, "replace-while-blocked", "d")
	assertPreviewPolicyWait(t, r, request, "execution_budget_exhausted")
	assertPreviewClaimBlocked(t, r, b, "execution_paused")
}

func TestScopePreviewProjectPolicySnapshotConsistency(t *testing.T) {
	r, b, _ := projectTwoGoals(t)
	policy := previewPolicy(t, r, ExecutionLimits{})
	ctx := context.Background()
	if _, err := r.store.db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		t.Fatal(err)
	}
	tx, err := r.store.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	clock := r.store.runtime
	clock.policy.Now = func() time.Time {
		previewPolicy(t, r, ExecutionLimits{})
		claim := scopeClaim(t, r, b, "concurrent-claim")
		if claim.Request == nil {
			t.Fatal(claim)
		}
		return time.Now()
	}
	snapshot, err := loadScopePreviewSnapshot(ctx, tx, b.Project, ExecutionScopeSelection{Mode: ScopeProject}, &clock)
	if err != nil || !reflect.DeepEqual(snapshot.Policy, policy) || len(snapshot.Runs) != 0 {
		t.Fatal("mixed policy/claim snapshot", snapshot, err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	fresh, err := r.PreviewExecutionScope(ctx, ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}})
	if err != nil || fresh.Policy.Revision != policy.Revision+1 || len(fresh.ExistingRuns) != 1 || len(fresh.ClaimCandidates) == 0 {
		t.Fatal(fresh, err)
	}
}

func TestScopeApprovalProjectPolicySemanticFenceAndReplay(t *testing.T) {
	for _, change := range []string{"approval", "budget"} {
		t.Run(change, func(t *testing.T) {
			r, b := previewFixture(t)
			ctx := context.Background()
			if change != "approval" {
				previewPolicy(t, r, ExecutionLimits{})
			}
			request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
			command := scopeApprovalDraft(t, r, request, "old-preview")
			limits := ExecutionLimits{}
			if change == "budget" {
				limits.Budget.InputTokens = policyValue(0)
			}
			previewPolicy(t, r, limits)
			_, err := r.ApproveExecutionScope(ctx, command)
			if !errors.Is(err, ErrScopePreviewStale) {
				t.Fatal("semantic change accepted old preview", err)
			}
			fresh := scopeApprovalDraft(t, r, request, "fresh-preview")
			receipt, err := r.ApproveExecutionScope(ctx, fresh)
			if err != nil {
				t.Fatal(err)
			}
			previewPolicy(t, r, ExecutionLimits{Budget: ExecutionBudget{InputTokens: policyValue(20)}})
			assertScopeApprovalReplay(t, r, fresh, receipt)
		})
	}
}
