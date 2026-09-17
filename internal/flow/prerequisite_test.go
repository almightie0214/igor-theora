package flow

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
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
	c.Prerequisite = &MissingPrerequisite{Summary: "retained partial B work", Reason: "missing calculation", Resume: "continue B"}
	c.Stop = &WorkStop{Reason: "missing calculation", Completed: []string{}, Remaining: []string{"continue B"}, Evidence: []string{"retained B checkpoint"}, ResumeCondition: "prerequisite result is accepted", NextAction: "produce the prerequisite", MissingPrerequisite: c.Prerequisite}
	return r, c
}

func acceptPrerequisiteDesign(t *testing.T, r Root, c SettleCommand) PrerequisiteCommand {
	t.Helper()
	return acceptPrerequisiteDesignWith(t, r, c, nil)
}

func acceptPrerequisiteDesignWith(t *testing.T, r Root, c SettleCommand, change func(*PrerequisiteDesign)) PrerequisiteCommand {
	t.Helper()
	ctx := context.Background()
	if _, err := r.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
	a, err := r.RequestPrerequisiteAnalysis(ctx, PrerequisiteRequest{Project: c.Project, Source: c.RunID, CommandID: c.RunID + "/analysis"})
	if err != nil {
		t.Fatal(err)
	}
	b := prerequisiteBundle()
	q, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: b.ID, CommandID: "analysis-claim"})
	if err != nil || q.Request == nil || q.Request.Node != a.Node {
		t.Fatal(q, err)
	}
	design := PrerequisiteDesign{Source: c.RunID, ExpectedRevision: a.Revision, After: "seed", Before: "B", Reason: "same work", Work: "calculate", Result: "value", Role: "implementer", Input: "specification", Output: "implementation"}
	if change != nil {
		change(&design)
	}
	raw := canonicalJSON(struct {
		Prerequisite PrerequisiteDesign `json:"prerequisite"`
	}{design})
	result := successResult(*q.Request)
	result.CommandID, result.ResultID = "analysis-result", "analysis-result"
	result.Outcome = "analyzed"
	result.Outputs = []ArtifactOutput{{Port: "repair_proposal", Type: "repair_proposal", Payload: raw, Digest: sha256.Sum256(raw)}}
	receipt, err := r.Settle(ctx, result)
	if err != nil {
		t.Fatal(err)
	}
	return PrerequisiteCommand{Project: c.Project, Source: c.RunID, CommandID: c.RunID + "/apply", AnalysisRun: q.Request.RunID, ProposalArtifact: receipt.Artifacts["repair_proposal"].ID, ProposalDigest: sha256.Sum256(raw), Design: design}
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
	command := acceptPrerequisiteDesign(t, r, blocked)
	r = reopenPrerequisite(t, r)
	applied, err := r.ApplyPrerequisite(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	assertPrerequisiteNoClaim(t, r, "still-blocked")
	r = reopenPrerequisite(t, r)
	replay, err := r.ApplyPrerequisite(ctx, command)
	if err != nil || replay != applied {
		t.Fatal("apply replay", replay, err)
	}
	changed := command
	changed.Design.Work = "different"
	if _, err = r.ApplyPrerequisite(ctx, changed); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal("changed payload accepted", err)
	}
	release := PrerequisiteRequest{Project: command.Project, Source: command.Source, CommandID: "release"}
	released, err := r.ReleasePrerequisite(ctx, release)
	if err != nil || !released.Resumed {
		t.Fatal(released, err)
	}
	r = reopenPrerequisite(t, r)
	if replay, err := r.ReleasePrerequisite(ctx, release); err != nil || replay != released {
		t.Fatal(replay, err)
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
	raw = []byte(`{"Resolution":"calculated value"}`)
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
	c := acceptPrerequisiteDesign(t, r, blocked)
	ctx := context.Background()
	applied, err := r.ApplyPrerequisite(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	items, err := r.QueryPrerequisites(ctx, c.Project)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	if items[0].AcceptedRevision != c.Design.ExpectedRevision || items[0].AcceptedRevision == applied.Revision {
		t.Fatal("latest graph replaced immutable admission", items[0])
	}
	if _, err = r.ApplyPrerequisite(ctx, c); err != nil {
		t.Fatal("sealed command replay changed", err)
	}
}
