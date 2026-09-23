package flow

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestScopePreviewProjectPolicyCapacityEnvelope(t *testing.T) {
	r, b, _ := projectTwoGoals(t)
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
	var digest [32]byte
	for _, tc := range []struct{ global, project, want int }{{2, 1, 1}, {1, 2, 1}, {2, 2, 2}, {2, 1, 1}, {2, 2, 2}} {
		r.store.runtime.policy.Capacity = tc.global
		policy := previewPolicy(t, r, ExecutionLimits{Concurrency: tc.project})
		p, err := r.PreviewExecutionScope(context.Background(), request)
		if err != nil || len(p.ClaimCandidates) != tc.want || !reflect.DeepEqual(p.Policy, policy) {
			t.Fatal(tc, p, err)
		}
		if digest != ([32]byte{}) && p.CandidateDigest != digest {
			t.Fatal("capacity-only revision changed semantic digest")
		}
		digest = p.CandidateDigest
	}
}

func TestScopePreviewProjectPolicyQuarantineAndShrink(t *testing.T) {
	r, b, other := projectTwoGoals(t)
	previewPolicy(t, r, ExecutionLimits{Concurrency: 2})
	first := scopeClaim(t, r, b, "claim-a")
	secondCommand := ClaimCommand{Project: b.Project, Goal: other.ID, CommandID: "claim-b"}
	second, err := r.Claim(context.Background(), secondCommand)
	if err != nil || first.Request == nil || second.Request == nil {
		t.Fatal(first, second, err)
	}
	before := policyOwnedRows(t, r)
	previewPolicy(t, r, ExecutionLimits{Concurrency: 1})
	assertPolicyOwnedRows(t, r, before)
	over, err := r.PreviewExecutionScope(context.Background(), ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}})
	if err != nil || len(over.ClaimCandidates) != 0 || over.Observation.ActiveSlots != 2 {
		t.Fatal("lowered ceiling did not preserve excess occupancy", over, err)
	}
	// Drain one owner while occupancy still equals the lowered ceiling.
	settleScopeTask(t, r, *first.Request)
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeGoals, Goals: []GoalID{b.ID}}}
	active := assertPreviewPolicyWait(t, r, request, "capacity_wait")
	expired := time.Now().Add(2 * time.Minute)
	r.store.runtime.policy.Now = func() time.Time { return expired }
	if err := r.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	quarantined := assertPreviewPolicyWait(t, r, request, "capacity_wait")
	if len(quarantined.ExistingRuns) != 1 || quarantined.ExistingRuns[0].SlotState != "active" || active.Observation.ActiveSlots != 1 {
		t.Fatal(quarantined)
	}
	owned := policyOwnedRows(t, r)
	previewPolicy(t, r, ExecutionLimits{Concurrency: 2})
	available, err := r.PreviewExecutionScope(context.Background(), request)
	if err != nil || len(available.ClaimCandidates) != 1 || available.CandidateDigest != quarantined.CandidateDigest {
		t.Fatal(available, err)
	}
	assertPolicyOwnedRows(t, r, owned)
	assertPolicyClaimReplay(t, r, secondCommand, second)
}

func assertPolicyClaimReplay(t *testing.T, r Root, command ClaimCommand, want ClaimReceipt) {
	t.Helper()
	replay, err := r.Claim(context.Background(), command)
	if err != nil || !replay.Replayed || !reflect.DeepEqual(replay.Request, want.Request) {
		t.Fatal("historical claim policy changed", replay, err)
	}
}

func assertPolicyOwnedRows(t *testing.T, r Root, want map[string][]string) {
	t.Helper()
	if !reflect.DeepEqual(want, policyOwnedRows(t, r)) {
		t.Fatal("policy or preview rewrote execution ownership")
	}
}

func TestScopePreviewProjectPolicyPreservesOtherReasons(t *testing.T) {
	r, b, other := projectTwoGoals(t)
	resources := ExecutionResources{EffectKeys: []string{"shared"}}
	claim, err := r.Claim(context.Background(), ClaimCommand{Project: b.Project, Goal: other.ID, CommandID: "resource-owner", Resources: map[NodeID]ExecutionResources{"other-node": resources}})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	previewPolicy(t, r, ExecutionLimits{Concurrency: 2, Budget: ExecutionBudget{InputTokens: policyValue(0)}})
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
	policy := previewPolicy(t, r, ExecutionLimits{Concurrency: 2})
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
		previewPolicy(t, r, ExecutionLimits{Concurrency: 1})
		claim := scopeClaim(t, r, b, "concurrent-claim")
		if claim.Request == nil {
			t.Fatal(claim)
		}
		return time.Now()
	}
	snapshot, err := loadScopePreviewSnapshot(ctx, tx, b.Project, ExecutionScopeSelection{Mode: ScopeProject}, &clock)
	if err != nil || !reflect.DeepEqual(snapshot.Policy, policy) || snapshot.ProjectAvailable != 2 || snapshot.Observation.ActiveSlots != 0 {
		t.Fatal("mixed policy/slot snapshot", snapshot, err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	fresh, err := r.PreviewExecutionScope(ctx, ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}})
	if err != nil || fresh.Policy.Revision != policy.Revision+1 || len(fresh.ClaimCandidates) != 0 || fresh.Observation.ActiveSlots != 1 {
		t.Fatal(fresh, err)
	}
}

func TestScopeApprovalProjectPolicySemanticFenceAndReplay(t *testing.T) {
	for _, change := range []string{"approval", "budget", "concurrency"} {
		t.Run(change, func(t *testing.T) {
			r, b := previewFixture(t)
			ctx := context.Background()
			if change != "approval" {
				previewPolicy(t, r, ExecutionLimits{Concurrency: 2})
			}
			request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
			command := scopeApprovalDraft(t, r, request, "old-preview")
			limits := ExecutionLimits{Concurrency: 1}
			if change == "budget" {
				limits.Budget.InputTokens = policyValue(0)
			}
			previewPolicy(t, r, limits)
			_, err := r.ApproveExecutionScope(ctx, command)
			if change == "concurrency" {
				if err != nil {
					t.Fatal("capacity-only change invalidated approval", err)
				}
			} else if !errors.Is(err, ErrScopePreviewStale) {
				t.Fatal("semantic change accepted old preview", err)
			}
			fresh := scopeApprovalDraft(t, r, request, "fresh-preview")
			receipt, err := r.ApproveExecutionScope(ctx, fresh)
			if err != nil {
				t.Fatal(err)
			}
			previewPolicy(t, r, ExecutionLimits{Concurrency: 2, Budget: ExecutionBudget{InputTokens: policyValue(20)}})
			assertScopeApprovalReplay(t, r, fresh, receipt)
		})
	}
}
