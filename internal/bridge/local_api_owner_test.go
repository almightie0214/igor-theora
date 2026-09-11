package bridge

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func localResult[T any](t *testing.T, api *LocalAPI, token, route string, command any) T {
	t.Helper()
	w := localRequest(t, api, token, route, command)
	if w.Code != 200 {
		t.Fatalf("%s: %d %s", route, w.Code, w.Body.String())
	}
	var result T
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestLocalAPIPublishScopeAndPolicyReceipts(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	ctx := context.Background()
	publish := flow.PublishCommand{Project: "project", CommandID: "initial-input", Bundle: harnessBundle()}
	first := localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", publish)
	replay := localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", publish)
	if first != replay {
		t.Fatal("duplicate input changed receipt")
	}
	bundle, err := rt.root.flow.QueryBundle(ctx, "project", "goal", 0)
	if err != nil || len(bundle.Tasks) != 2 {
		t.Fatalf("owner publish: %+v %v", bundle, err)
	}
	preview := localResult[flow.ExecutionScopePreview](t, api, token, "/api/flow/scope/preview", localScopePreview{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}})
	approve := localScopeApproval{Project: "project", CommandID: "scope", Selection: preview.Selection, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest}
	scope := localResult[flow.ExecutionScopeReceipt](t, api, token, "/api/flow/scope/approve", approve)
	if scope.Revision != 1 {
		t.Fatal(scope)
	}
	approve.CommandID = "stale-scope"
	if w := localRequest(t, api, token, "/api/flow/scope/approve", approve); w.Code != 409 {
		t.Fatalf("stale scope: %d", w.Code)
	}
	policy := flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "policy", Limits: flow.ExecutionLimits{Concurrency: 2}, Reason: "operator budget"}
	receipt := localResult[flow.ExecutionPolicyReceipt](t, api, token, "/api/flow/policy", policy)
	if receipt.Principal != "operator" || receipt.Revision != 1 {
		t.Fatal(receipt)
	}
	policy.CommandID = "over-ceiling"
	policy.ExpectedRevision = 1
	policy.Limits.Concurrency = 3
	if w := localRequest(t, api, token, "/api/flow/policy", policy); w.Code != 409 {
		t.Fatalf("authority ceiling: %d", w.Code)
	}
	current := localResult[flow.RuntimeQuery](t, api, token, "/api/flow/runtime/query", localQuery{Project: "project", Goal: "goal"})
	for _, node := range current.Nodes {
		if node.LatestRun != "" {
			t.Fatal("API scheduled a Run")
		}
	}
}

func TestLocalAPIPauseResumeAndReopen(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	c := flow.SetExecutionPausedCommand{Project: "project", CommandID: "pause", Paused: true, Reason: "drain"}
	first := localResult[flow.ExecutionControlReceipt](t, api, token, "/api/flow/control", c)
	if !first.Paused || first.Principal != "operator" {
		t.Fatal(first)
	}
	resume := flow.SetExecutionPausedCommand{Project: "project", CommandID: "resume", ExpectedRevision: 1, Reason: "resume"}
	if w := localRequest(t, api, token, "/api/flow/control", resume); w.Code != 409 {
		t.Fatalf("resume without approvals: %d", w.Code)
	}
	harnessPublish(t, rt.root.flow)
	localResult[flow.ExecutionPolicyReceipt](t, api, token, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "bounded-policy", ExpectedRevision: 1, Limits: flow.ExecutionLimits{Concurrency: 2}, Reason: "within session ceiling"})
	resume.ExpectedScopeRevision = 1
	resumed := localResult[flow.ExecutionControlReceipt](t, api, token, "/api/flow/control", resume)
	if resumed.Paused || resumed.PolicyRevision == 0 {
		t.Fatal("resume did not consume owner approvals")
	}
	// Reopen the same durable owners without carrying session authorization forward.
	api.Close()
	rt.agents.store.Shutdown()
	rt.root.flow.Shutdown()
	reopened, err := flow.Open(context.Background(), rt.database)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Shutdown()
	got, err := reopened.SetExecutionPaused(context.Background(), api.flowCaller(), c)
	if err != nil || !reflect.DeepEqual(first, got) {
		t.Fatalf("reopen receipt: %+v %v", got, err)
	}
}

func TestLocalAPICrewPublishAndQuery(t *testing.T) {
	api, token, _ := localAPIFixture(t, true)
	command := crewRuntimeFixture(t)
	command.Routes = nil // This test covers config receipts, not catalog admission.
	first := localResult[crew.ConfigRevision](t, api, token, "/api/crew/publish", command)
	replay := localResult[crew.ConfigRevision](t, api, token, "/api/crew/publish", command)
	query := localResult[crew.ConfigRevision](t, api, token, "/api/crew/query", localQuery{Project: "project", Revision: first.Revision})
	if !reflect.DeepEqual(first, replay) || !reflect.DeepEqual(first, query) {
		t.Fatal("Crew receipt/query mismatch")
	}
	// Crew requires an exact receipt revision; zero must not substitute latest.
	if w := localRequest(t, api, token, "/api/crew/query", localQuery{Project: "project", Revision: 0}); w.Code != 404 {
		t.Fatalf("Crew revision zero: %d %s", w.Code, w.Body.String())
	}
}

func TestLocalAPIStudioApprovalAndRotation(t *testing.T) {
	api, token, _ := localAPIFixture(t, true)
	profiles := localResult[[]studio.ProcessProfile](t, api, token, "/api/studio/profiles/query", localQuery{Project: "project"})
	p := profiles[0]
	c := studio.ApprovalCommand{Project: "project", Command: "approve-profile", Approver: "operator", PolicyRevision: "policy-v1", Profile: p.ID, ProfileRevision: p.Revision, Platform: p.Platform, ScopeDigest: [32]byte{1}, RiskRevision: p.RiskRevision, RiskDigest: p.RiskDigest, ApprovedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour)}
	first := localResult[studio.ProcessApproval](t, api, token, "/api/studio/profile/approve", c)
	replay := localResult[studio.ProcessApproval](t, api, token, "/api/studio/profile/approve", c)
	if !reflect.DeepEqual(first, replay) {
		t.Fatal("approval replay changed")
	}
	c.Command, c.Approver = "forged", "agent"
	if w := localRequest(t, api, token, "/api/studio/profile/approve", c); w.Code != 403 {
		t.Fatalf("forged approver: %d", w.Code)
	}
	c.Command, c.Approver, c.ProfileRevision = "stale", "operator", 999
	if w := localRequest(t, api, token, "/api/studio/profile/approve", c); w.Code != 409 {
		t.Fatalf("stale profile: %d", w.Code)
	}
	revoked := localResult[studio.ProcessApprovalStatus](t, api, token, "/api/studio/profile/revoke", localRevocationCommand{Project: "project", Command: "revoke", ApprovalID: first.ID, ApprovalCommand: "approve-profile"})
	if len(revoked.Revocations) != 1 || !reflect.DeepEqual(revoked.Approval, first) {
		t.Fatal("revocation rewrote approval")
	}
	rotation := localRotationCommand{Project: "project", Command: "rotation", Provider: "openai", Mode: studio.RotationContinuity}
	r := localResult[studio.RotationSnapshot](t, api, token, "/api/studio/rotation", rotation)
	replayRotation := localResult[studio.RotationSnapshot](t, api, token, "/api/studio/rotation", rotation)
	if r != replayRotation || r.Revision != 1 {
		t.Fatal("rotation receipt mismatch")
	}
	rotation.Command = "stale-rotation"
	if w := localRequest(t, api, token, "/api/studio/rotation", rotation); w.Code != 409 {
		t.Fatalf("stale rotation: %d", w.Code)
	}
}
