package flow

import (
	"crypto/sha256"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func cappedInvestigationFixture(t *testing.T, action string) (Root, InvestigationCommand, InvestigationSource) {
	t.Helper()
	b := prerequisiteBundle()
	b.Tasks[0].Workflow.Development.ConflictAnalysis.InvestigateStops = true
	b.Tasks[0].Workflow.Development.ConflictAnalysis.MaxAnalyses = 1
	r, stop := prerequisiteBlockedBundle(t, b)
	stop.Prerequisite, stop.Stop.MissingPrerequisite = nil, nil
	stop.Reason = "work_blocked"
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	items, err := r.QueryInvestigations(t.Context(), stop.Project)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	a, err := r.RequestInvestigation(t.Context(), InvestigationRequest{Project: stop.Project, Source: stop.RunID, CommandID: "capped-analysis"})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: stop.Project, Goal: b.ID, CommandID: "capped-analysis-claim"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	material, err := r.ReadClaimMaterial(t.Context(), *claim.Request)
	if err != nil {
		t.Fatal(err)
	}
	p := InvestigationPlan{Source: stop.RunID, ResultDigest: items[0].Source.ResultDigest, ExpectedWorkflowRun: a.WorkflowRun, Guidance: "use the original specification", ResumeCondition: InvestigationResumeCondition{Input: "specification", Digest: material.Inputs["specification"].Digest}, Evidence: []string{claim.Request.Inputs["specification"].ID}}
	wireAction := action
	if action == "revise_plan" {
		wireAction = "continue_work"
		p.ResumeCondition.Digest[0]++
	}
	raw, _ := json.Marshal(struct {
		Action        string
		Investigation InvestigationPlan
	}{wireAction, p})
	result := successResult(*claim.Request)
	result.CommandID, result.ResultID, result.Outcome = "capped-result", "capped-result", "analyzed"
	result.Outputs = []ArtifactOutput{{Port: "repair_proposal", Type: "repair_proposal", Payload: raw, Digest: sha256.Sum256(raw)}}
	receipt, err := r.Settle(t.Context(), result)
	if err != nil {
		t.Fatal(err)
	}
	c := InvestigationCommand{Project: stop.Project, Source: stop.RunID, CommandID: "capped-apply", AnalysisRun: claim.Request.RunID, Artifact: receipt.Artifacts["repair_proposal"].ID, Digest: sha256.Sum256(raw)}
	decision, err := r.ApplyInvestigation(t.Context(), c)
	if err != nil || decision.Action != wireAction && decision.Action != action {
		t.Fatal(decision, err)
	}
	return r, c, items[0].Source
}

func completionCommandForInvestigation(t *testing.T, r Root, source InvestigationSource) TaskCompletionRecoveryCommand {
	t.Helper()
	caller := ownerWakeCaller(ExecutionRequest{Project: source.Project})
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: source.Project, Goal: source.Goal, Task: source.Task}, StartExact)
	start := startFromPreview(t, r, caller, preview, "capped-completion-start")
	if len(start.Paths) != 1 {
		t.Fatal("Start did not preserve a selected Task completion path", start)
	}
	p := start.Paths[0]
	lineage, err := r.QueryTaskCompletionLineage(t.Context(), source.Project, source.Goal, source.Task)
	if err != nil {
		t.Fatal(err)
	}
	c := TaskCompletionRecoveryCommand{Project: source.Project, Goal: source.Goal, Task: source.Task, SourceWork: source.WorkUnit, SourceRun: source.Run, ResultDigest: source.ResultDigest, CommandID: "capped-completion-recover", PathReference: p.Reference, ExpectedWorkflowRun: lineage.WorkflowRun, IntentDigest: p.IntentDigest, ScopeRevision: start.ScopeRevision, HoldGeneration: p.HoldGeneration, OwnerEvidence: &TaskCompletionOwnerEvidence{FreshEligible: true}}
	binding, err := r.QueryTaskCompletionRecoveryBinding(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	c.OwnerEvidence.Sources = binding.Sources
	return c
}

func TestTaskCompletionAnalysisLimitPreservesAcceptedEvidence(t *testing.T) {
	for _, action := range []string{"revise_plan", "observe", "user_decision"} {
		t.Run(action, func(t *testing.T) {
			r, analysis, source := cappedInvestigationFixture(t, action)
			before, err := r.QueryRunDetail(t.Context(), source.Project, source.Goal, analysis.AnalysisRun)
			if err != nil {
				t.Fatal(err)
			}
			c := completionCommandForInvestigation(t, r, source)
			out, err := r.RecoverTaskCompletion(t.Context(), c)
			if action != "revise_plan" {
				if err == nil {
					t.Fatal("non-exhaustion decision bypassed", action)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			after, err := r.QueryRunDetail(t.Context(), source.Project, source.Goal, analysis.AnalysisRun)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("accepted analysis changed", err)
			}
			items, err := r.QueryInvestigations(t.Context(), source.Project)
			if err != nil || len(items) != 1 || !items[0].AnalysisLimitReached || items[0].State != WorkSucceeded {
				t.Fatal(items, err)
			}
			claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "capped-fresh-claim"})
			if err != nil || claim.Request == nil || claim.Request.WorkUnit != out.WorkUnit {
				t.Fatal("accepted prerequisite not preserved", claim, err)
			}
		})
	}
}

func TestTaskCompletionAnalysisLimitWithoutNewAnalysis(t *testing.T) {
	r, _, original := cappedInvestigationFixture(t, "continue_work")
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: original.Project, Goal: original.Goal, CommandID: "next-source-claim"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	stop := successResult(*claim.Request)
	stop.CommandID, stop.ResultID = "next-source-stop", "next-source-stop"
	stop.Class, stop.Outcome, stop.Outputs = "parked", "", nil
	stop.Reason, stop.Stop, stop.RemainingWork = "work_blocked", original.Stop, strings.Join(original.Stop.Remaining, "\n")
	if _, err = r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	items, err := r.QueryInvestigations(t.Context(), original.Project)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Source.Run != stop.RunID {
			continue
		}
		if !item.AnalysisLimitReached || item.Analysis != nil {
			t.Fatal("cap is not observable", item)
		}
		c := completionCommandForInvestigation(t, r, item.Source)
		out, err := r.RecoverTaskCompletion(t.Context(), c)
		if err != nil {
			t.Fatal(err)
		}
		next, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "no-analysis-fresh"})
		if err != nil || next.Request == nil || next.Request.WorkUnit != out.WorkUnit {
			t.Fatal(next, err)
		}
		return
	}
	t.Fatal("new source missing")
}

func TestTaskCompletionCappedAnalysisContinuationPreservesAcceptedEvidence(t *testing.T) {
	r, _, source := cappedInvestigationFixture(t, "revise_plan")
	c := completionCommandForInvestigation(t, r, source)
	c.OwnerEvidence.ContinuationReady = true
	out, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil || !out.Continued {
		t.Fatal(out, err)
	}
	items, err := r.QueryInvestigations(t.Context(), c.Project)
	if err != nil || len(items) != 1 || !items[0].AnalysisLimitReached || items[0].State != WorkSucceeded {
		t.Fatal("accepted analysis or cap changed", items, err)
	}
	next, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "capped-continuation"})
	if err != nil || next.Request == nil || next.Request.WorkUnit != c.SourceWork || next.Request.ContinuationRun != c.SourceRun {
		t.Fatal("verified work did not continue", next, err)
	}
}
