package flow

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func prerequisiteBundle() GoalBundle {
	b := integrationBundle("p", "target", 0)
	g := &b.Tasks[0].Graph
	g.Nodes[0].Outputs = append(g.Nodes[0].Outputs, developmentPort("workspace", "workspace_receipt"))
	p := *g.Nodes[0].Policy
	g.Development.Executors = append(g.Development.Executors, DevelopmentExecutor{Stage: DevelopmentImplement, ExecutorKey: "implementer", Policy: p})
	g.Development.ConflictAnalysis = &ConflictAnalysisPolicy{ExecutorKey: "conductor", BudgetReference: "analysis", MaxAnalyses: 3, Retry: p}
	g.Development.ConflictRepair = &ConflictRepairPolicy{PrerequisiteRecovery: true, PolicyReference: "policy", ScopeReference: fmtIntent(b, b.Tasks[0].ID), AuthorityReference: "authority", BudgetReference: "budget", MaxRepairs: 2, Allowed: []ConflictRepairAction{ConflictOriginalImplementer}}
	n := developmentNodeFor(*g, DevelopmentExpansionNode{ID: "B", Stage: DevelopmentImplement})
	finalizer := developmentNodeFor(*g, DevelopmentExpansionNode{ID: "B-finalize", Stage: DevelopmentFinalize})
	g.Nodes = append(g.Nodes, n, finalizer)
	g.Development.Nodes = append(g.Development.Nodes, DevelopmentNodeBinding{ID: "B", Stage: DevelopmentImplement, Round: 1, BranchID: "main"})
	g.Development.Nodes = append(g.Development.Nodes, DevelopmentNodeBinding{ID: "B-finalize", Stage: DevelopmentFinalize, Round: 1, BranchID: "main"})
	for i := range g.Edges {
		if g.Edges[i].Output == "implementation" {
			g.Edges[i].From = "B-finalize"
		}
	}
	for _, port := range n.Inputs {
		g.Edges = append(g.Edges, Edge{From: "seed", To: "B", Kind: Consumes, Input: port.Name, Output: port.Name})
	}
	g.Edges = append(g.Edges,
		Edge{From: "B", To: "B-finalize", Kind: Consumes, Input: "submission", Output: "submission"},
		Edge{From: "B", To: "B-finalize", Kind: OnOutcome, Outcome: string(DevelopmentSubmitted)},
		Edge{From: "B-finalize", To: NodeID(DevelopmentPrepare), Kind: RequiresSuccess},
	)
	return b
}

func prerequisiteBlocked(t *testing.T) (Root, SettleCommand) {
	t.Helper()
	return prerequisiteBlockedBundle(t, prerequisiteBundle())
}

func prerequisiteBlockedBundle(t *testing.T, b GoalBundle) (Root, SettleCommand) {
	t.Helper()
	ctx := context.Background()
	r := integrationRoot(t)
	integrationReadyBundle(t, r, b)
	q, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "B"})
	if err != nil || q.Request == nil || q.Request.Node != "B" {
		t.Fatal(q, err)
	}
	c := successResult(*q.Request)
	c.CommandID, c.ResultID = "B-result", "B-result"
	c.Class, c.Outcome, c.Outputs = "parked", "", nil
	c.Reason = "missing_prerequisite"
	c.Checkpoint = []byte("retained B checkpoint")
	c.RemainingWork = "continue B"
	c.Prerequisite = &MissingPrerequisite{Summary: "retained partial B work", Reason: "missing calculation", Resume: "continue B", WorkspaceDigest: [32]byte{1}}
	c.Stop = &WorkStop{Reason: "missing calculation", Completed: []string{}, Remaining: []string{"continue B"}, Evidence: []string{"retained B checkpoint"}, ResumeCondition: "prerequisite result is accepted", NextAction: "produce the prerequisite", MissingPrerequisite: c.Prerequisite}
	return r, c
}

func acceptPrerequisiteInvestigation(t *testing.T, r Root, c SettleCommand) InvestigationCommand {
	t.Helper()
	return acceptPrerequisiteInvestigationWith(t, r, c, nil)
}

func acceptPrerequisiteInvestigationWith(t *testing.T, r Root, c SettleCommand, change func(*InvestigationPlan)) InvestigationCommand {
	t.Helper()
	ctx := context.Background()
	if _, err := r.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
	items, err := r.QueryInvestigations(ctx, c.Project)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	a, err := r.RequestInvestigation(ctx, InvestigationRequest{Project: c.Project, Source: c.RunID, CommandID: c.RunID + "/investigation"})
	if err != nil {
		t.Fatal(err)
	}
	b := prerequisiteBundle()
	q, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: b.ID, CommandID: "analysis-claim"})
	if err != nil || q.Request == nil || q.Request.Node != a.Node {
		t.Fatal(q, err)
	}
	material, err := r.ReadClaimMaterial(ctx, *q.Request)
	if err != nil {
		t.Fatal(err)
	}
	plan := InvestigationPlan{Source: c.RunID, ResultDigest: items[0].Source.ResultDigest, ExpectedRevision: a.Revision, Guidance: "insert the missing prerequisite in the same task", ResumeCondition: InvestigationResumeCondition{Input: "specification", Digest: material.Inputs["specification"].Digest}, Evidence: []string{q.Request.Inputs["specification"].ID}, Prerequisite: &InvestigationPrerequisite{Reason: "same work", Work: "calculate", Result: "value", Role: "implementer", Input: "specification", Output: "implementation"}}
	if change != nil {
		change(&plan)
	}
	raw := canonicalJSON(struct {
		Action        string
		Investigation InvestigationPlan
	}{"continue_work", plan})
	result := successResult(*q.Request)
	result.CommandID, result.ResultID = "analysis-result", "analysis-result"
	result.Outcome = "analyzed"
	result.Outputs = []ArtifactOutput{{Port: "repair_proposal", Type: "repair_proposal", Payload: raw, Digest: sha256.Sum256(raw)}}
	receipt, err := r.Settle(ctx, result)
	if err != nil {
		t.Fatal(err)
	}
	return InvestigationCommand{Project: c.Project, Source: c.RunID, CommandID: c.RunID + "/apply", AnalysisRun: q.Request.RunID, Artifact: receipt.Artifacts["repair_proposal"].ID, Digest: sha256.Sum256(raw)}
}

func reopenPrerequisite(t *testing.T, r Root) Root {
	t.Helper()
	r = reopenDevelopmentDatabase(t, r)
	if err := r.Initialize(context.Background(), RuntimePolicy{Capacity: 8, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPrerequisiteCheckpointsAndReplay(t *testing.T) {
	r, blocked := prerequisiteBlocked(t)
	ctx := context.Background()
	first, err := r.Settle(ctx, blocked)
	if err != nil {
		t.Fatal(err)
	}
	r = reopenPrerequisite(t, r)
	again, err := r.Settle(ctx, blocked)
	if err != nil || !reflect.DeepEqual(first, again) {
		t.Fatal("block replay", again, err)
	}
	command := acceptPrerequisiteInvestigation(t, r, blocked)
	r = reopenPrerequisite(t, r)
	decision, err := r.ApplyInvestigation(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Resumed {
		t.Fatal(decision)
	}
	items, err := r.QueryPrerequisites(ctx, command.Project)
	if err != nil || len(items) != 1 || items[0].Applied == nil {
		t.Fatal(items, err)
	}
	applied := *items[0].Applied
	r = reopenPrerequisite(t, r)
	replay, err := r.ApplyInvestigation(ctx, command)
	if err != nil || replay != decision {
		t.Fatal("apply replay", replay, err)
	}
	assertPrerequisiteContinuation(t, r, blocked, applied)
}

func assertPrerequisiteNoClaim(t *testing.T, r Root, id string) {
	t.Helper()
	b := prerequisiteBundle()
	q, err := r.Claim(context.Background(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: id})
	if err != nil || q.Request != nil {
		t.Fatal("blocked node escaped", q, err)
	}
}

func assertPrerequisiteContinuation(t *testing.T, r Root, blocked SettleCommand, applied PrerequisiteReceipt) {
	t.Helper()
	ctx := context.Background()
	b := prerequisiteBundle()
	finalizerRun := settlePrerequisiteWork(t, r, b, blocked, applied)
	q, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "B-resume"})
	if err != nil || q.Request == nil || q.Request.Node != "B" {
		t.Fatal(q, err)
	}
	if q.Request.ContinuationRun != blocked.RunID || string(q.Request.Checkpoint) != string(blocked.Checkpoint) || q.Request.Inputs["prerequisite"].ProducerRun != finalizerRun {
		t.Fatal("continuation lineage or C result lost", q)
	}
	assertPrerequisiteOriginalResult(t, r, blocked)
}

func settlePrerequisiteWork(t *testing.T, r Root, b GoalBundle, blocked SettleCommand, applied PrerequisiteReceipt) string {
	t.Helper()
	ctx := context.Background()
	q, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "C"})
	if err != nil || q.Request == nil || q.Request.Node != applied.Node {
		t.Fatal("C must run first", q, err)
	}
	c := successResult(*q.Request)
	c.CommandID, c.ResultID = "C-result", "C-result"
	c.Outcome = string(DevelopmentSubmitted)
	raw := []byte(`{"Submission":"sealed"}`)
	p := developmentPort("submission", "implementation_submission")
	c.Outputs = []ArtifactOutput{{Port: p.Name, Type: p.Type, Payload: raw, Digest: sha256.Sum256(raw)}}
	plan, err := r.PlanDevelopment(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.SettleDevelopment(ctx, c, DevelopmentExpansionApplication{Plan: plan}); err != nil {
		t.Fatal(err)
	}
	finalizer, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "C-finalize"})
	if err != nil || finalizer.Request == nil || finalizer.Request.Node != NodeID(blocked.RunID+"/prerequisite-finalize") {
		t.Fatal("C finalizer must run", finalizer, err)
	}
	finalized := developmentStageResult(*finalizer.Request, DevelopmentFinalize, DevelopmentFinalized, "C-finalized")
	raw = []byte(`{"Implementation":{"Object":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Digest":[1,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0]},"Result":"calculated value","SubmissionDigest":[1,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0]}`)
	finalized.Outputs[0].Payload, finalized.Outputs[0].Digest = raw, sha256.Sum256(raw)
	if _, err = r.SettleDevelopmentResult(ctx, finalized, ""); err != nil {
		t.Fatal(err)
	}
	return finalizer.Request.RunID
}

func assertPrerequisiteOriginalResult(t *testing.T, r Root, blocked SettleCommand) {
	t.Helper()
	var original []byte
	if err := r.store.db.QueryRow(`SELECT result FROM flow_runs WHERE project=? AND id=?`, blocked.Project, blocked.RunID).Scan(&original); err != nil {
		t.Fatal(err)
	}
	var old SettleCommand
	if json.Unmarshal(original, &old) != nil || old.Prerequisite == nil || old.Class != "parked" {
		t.Fatal("original result overwritten")
	}
}

func TestPrerequisiteAcceptedRevisionRemainsAdmissionAfterGraphAdvance(t *testing.T) {
	r, blocked := prerequisiteBlocked(t)
	c := acceptPrerequisiteInvestigation(t, r, blocked)
	if _, err := r.ApplyInvestigation(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	items, err := r.QueryPrerequisites(context.Background(), c.Project)
	if err != nil || len(items) != 1 || items[0].Applied == nil || items[0].Applied.Revision.Revision == 0 {
		t.Fatal(items, err)
	}
}
