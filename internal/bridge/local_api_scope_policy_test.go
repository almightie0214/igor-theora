package bridge

import (
	"context"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestLocalAPIScopePreviewPolicyMatchesAdmission(t *testing.T) {
	for _, blocked := range []string{"capacity_wait", "execution_budget_exhausted", "execution_policy_required"} {
		t.Run(blocked, func(t *testing.T) {
			api, token, rt := localAPICapacityFixture(t, true, 2)
			publishScopePolicyGoals(t, api, token)
			request := localScopePreview{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}}
			initial := localResult[flow.ExecutionScopePreview](t, api, token, "/api/flow/scope/preview", request)
			localResult[flow.ExecutionScopeReceipt](t, api, token, "/api/flow/scope/approve", localScopeApproval{Project: "project", CommandID: "scope", Selection: initial.Selection, ExpectedGraphs: initial.Graphs, PreviewDigest: initial.CandidateDigest})
			var policy flow.ExecutionPolicyReceipt
			if blocked != "execution_policy_required" {
				limits := flow.ExecutionLimits{Concurrency: 1}
				if blocked == "execution_budget_exhausted" {
					zero := uint64(0)
					limits.Concurrency, limits.Budget.InputTokens = 2, &zero
				}
				policy = localResult[flow.ExecutionPolicyReceipt](t, api, token, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "policy", Limits: limits, Reason: "operator limit"})
			}
			if blocked == "capacity_wait" {
				p := localResult[flow.ExecutionScopePreview](t, api, token, "/api/flow/scope/preview", request)
				if len(p.ClaimCandidates) != 1 {
					t.Fatal("Project ceiling not shared", p.ClaimCandidates)
				}
				claim, err := rt.root.flow.Claim(context.Background(), flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "first"})
				if err != nil || claim.Request == nil || !reflect.DeepEqual(claim.Request.ExecutionPolicy, policy) {
					t.Fatal(claim, err)
				}
				request.Selection = flow.ExecutionScopeSelection{Mode: flow.ScopeGoals, Goals: []flow.GoalID{"other"}}
			}
			assertLocalScopePolicyBlocked(t, api, token, rt, request, blocked)
			current := localResult[flow.ExecutionPolicyReceipt](t, api, token, "/api/flow/policy/query", localQuery{Project: "project"})
			p := localResult[flow.ExecutionScopePreview](t, api, token, "/api/flow/scope/preview", request)
			if !reflect.DeepEqual(current, p.Policy) {
				t.Fatal("preview did not observe current receipt")
			}
			// Requery after a policy change restores availability without UI decisions.
			localResult[flow.ExecutionPolicyReceipt](t, api, token, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "restore", ExpectedRevision: current.Revision, Limits: flow.ExecutionLimits{Concurrency: 2}, Reason: "restore allowance"})
			ready := localResult[flow.ExecutionScopePreview](t, api, token, "/api/flow/scope/preview", request)
			if len(ready.ClaimCandidates) == 0 {
				t.Fatal("availability did not recover")
			}
			claim, err := rt.root.flow.ClaimProject(context.Background(), flow.ProjectClaimCommand{Project: "project", CommandID: "restored-claim"})
			if err != nil || claim.Request == nil || !reflect.DeepEqual(claim.Request.ExecutionPolicy, ready.Policy) {
				t.Fatal(claim, err)
			}
		})
	}
}

func publishScopePolicyGoals(t *testing.T, api *LocalAPI, token string) {
	t.Helper()
	localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", flow.PublishCommand{Project: "project", CommandID: "publish", Bundle: harnessBundle()})
	b := harnessBundle()
	b.ID, b.Key, b.Graph.ID = "other", "other", "other-tasks"
	b.Tasks, b.Edges = b.Tasks[1:], nil
	b.Tasks[0].ID, b.Tasks[0].Graph.Revision.ID = "other-task", "other-graph"
	b.Tasks[0].Graph.Nodes[0].ID = "other-node"
	b.Tasks[0].Graph.CompletionNodes = []flow.NodeID{"other-node"}
	localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", flow.PublishCommand{Project: "project", CommandID: "publish-other", Bundle: b})
}

func assertLocalScopePolicyBlocked(t *testing.T, api *LocalAPI, token string, rt *bridgeRuntime, request localScopePreview, reason string) {
	t.Helper()
	p := localResult[flow.ExecutionScopePreview](t, api, token, "/api/flow/scope/preview", request)
	if len(p.ClaimCandidates) != 0 {
		t.Fatal("blocked preview still offers candidates", p.ClaimCandidates)
	}
	ready := 0
	for _, n := range p.Nodes {
		if !n.DependencyReady {
			continue
		}
		ready++
		found := false
		for _, r := range n.Reasons {
			found = found || r.Code == reason
		}
		if !found {
			t.Fatal("missing policy reason", n)
		}
	}
	if ready == 0 {
		t.Fatal("lost dependency readiness")
	}
	goal, err := rt.root.flow.Claim(context.Background(), flow.ClaimCommand{Project: "project", Goal: "other", CommandID: "blocked-goal"})
	if err != nil || goal.Request != nil || goal.Reason != reason {
		t.Fatal(goal, err)
	}
	project, err := rt.root.flow.ClaimProject(context.Background(), flow.ProjectClaimCommand{Project: "project", CommandID: "blocked-project"})
	if err != nil || project.Request != nil || project.Reason != reason {
		t.Fatal(project, err)
	}
}
