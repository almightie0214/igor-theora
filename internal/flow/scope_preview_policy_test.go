package flow

import (
	"context"
	"fmt"
	"testing"
)

func previewPolicy(t *testing.T, r Root, limits ExecutionLimits) ExecutionPolicyReceipt {
	t.Helper()
	caller, command := policyFixture()
	caller.CrewCeiling, caller.ProjectCeiling = limits, limits
	current, err := r.QueryExecutionPolicy(context.Background(), caller, command.Project, 0)
	if err != nil {
		t.Fatal(err)
	}
	command.CommandID = fmt.Sprintf("preview-policy-%d", current.Revision)
	command.ExpectedRevision, command.Limits = current.Revision, limits
	receipt, err := r.UpdateExecutionPolicy(context.Background(), caller, command)
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func assertPreviewPolicyWait(t *testing.T, r Root, request ScopePreviewRequest, reason string) ExecutionScopePreview {
	t.Helper()
	before := queryCounts(t, r)
	p, err := r.PreviewExecutionScope(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.ClaimCandidates) != 0 {
		t.Errorf("policy-blocked preview has %d candidates, want 0 (%s)", len(p.ClaimCandidates), reason)
	}
	ready := 0
	for _, n := range p.Nodes {
		if n.DependencyReady {
			ready++
			if !hasReason(n.Reasons, reason) {
				t.Errorf("Node %s reasons %v, want %s", n.Node, n.Reasons, reason)
			}
		}
	}
	if ready == 0 || queryCounts(t, r) != before {
		t.Fatal("missing dependency-ready work or preview wrote state")
	}
	return p
}

func assertPreviewClaimBlocked(t *testing.T, r Root, b GoalBundle, reason string) {
	t.Helper()
	goal := scopeClaim(t, r, b, "policy-blocked-goal")
	project, err := r.ClaimProject(context.Background(), ProjectClaimCommand{Project: b.Project, CommandID: "policy-blocked-project"})
	if err != nil {
		t.Fatal(err)
	}
	for _, claim := range []ClaimReceipt{goal, project} {
		if claim.Request != nil || claim.Reason != reason {
			t.Fatalf("claim = %+v, want %s", claim, reason)
		}
	}
}

func TestScopePreviewProjectPolicyConcurrency(t *testing.T) {
	r, b, other := projectTwoGoals(t)
	previewPolicy(t, r, ExecutionLimits{Concurrency: 1})
	first := scopeClaim(t, r, b, "first")
	if first.Request == nil {
		t.Fatal(first)
	}
	// The selected Goal is idle, but another Goal owns the Project allowance.
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeGoals, Goals: []GoalID{other.ID}}}
	assertPreviewPolicyWait(t, r, request, "capacity_wait")
	assertPreviewClaimBlocked(t, r, other, "capacity_wait")
	settleScopeTask(t, r, *first.Request)
	p, err := r.PreviewExecutionScope(context.Background(), request)
	if err != nil || len(p.ClaimCandidates) != 1 {
		t.Fatal(p, err)
	}
}

func TestScopePreviewProjectPolicyZeroBudgets(t *testing.T) {
	for dimension, name := range []string{"steps", "input", "output", "reasoning", "cost", "wall"} {
		t.Run(name, func(t *testing.T) {
			r, b, _ := projectTwoGoals(t)
			limits := ExecutionLimits{Concurrency: 2}
			fields := []**uint64{&limits.Budget.MaxSteps, &limits.Budget.InputTokens, &limits.Budget.OutputTokens, &limits.Budget.ReasoningTokens, &limits.Budget.CostMicros, &limits.Budget.WallMilliseconds}
			*fields[dimension] = policyValue(0)
			previewPolicy(t, r, limits)
			request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
			assertPreviewPolicyWait(t, r, request, "execution_budget_exhausted")
			assertPreviewClaimBlocked(t, r, b, "execution_budget_exhausted")
		})
	}
}

func TestScopePreviewProjectPolicyRequiredAllowsDraft(t *testing.T) {
	r, b := previewFixture(t)
	request := ScopePreviewRequest{Project: b.Project, Selection: scopeUntil(DecisionSnapshot{Bundle: b}, "d")}
	p := assertPreviewPolicyWait(t, r, request, "execution_policy_required")
	if len(p.Decision.Required) != 3 || p.ScopeRevision != 0 {
		t.Fatal("unapproved draft lost closure", p)
	}
	command := scopeApprovalDraft(t, r, request, "scope-without-policy")
	if _, err := r.ApproveExecutionScope(context.Background(), command); err != nil {
		t.Fatal(err)
	}
	assertPreviewClaimBlocked(t, r, b, "execution_policy_required")
}
