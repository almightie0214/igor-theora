package flow

import (
	"crypto/sha256"
	"encoding/json"
	"testing"
)

func TestInvestigationRegistersOrdinaryAnalysisWithoutSourceSuccess(t *testing.T) {
	b := prerequisiteBundle()
	b.Tasks[0].Workflow.Development.ConflictAnalysis.InvestigateStops = true
	r, stop := prerequisiteBlockedBundle(t, b)
	stop.Prerequisite, stop.Stop.MissingPrerequisite = nil, nil
	stop.Reason = "work_blocked"
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	items, err := r.QueryInvestigations(t.Context(), stop.Project)
	if err != nil || len(items) != 1 {
		t.Fatalf("durable stop: %v %v", items, err)
	}
	c := InvestigationRequest{Project: stop.Project, Source: stop.RunID, CommandID: "investigate"}
	receipt, err := r.RequestInvestigation(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := r.RequestInvestigation(t.Context(), c)
	if err != nil || replay != receipt {
		t.Fatalf("request replay: %v %v", replay, err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: stop.Project, Goal: items[0].Source.Goal, CommandID: "claim-investigation"})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != receipt.WorkUnit {
		t.Fatalf("investigation must run while source parked: %+v %v", claim, err)
	}
	material, err := r.ReadClaimMaterial(t.Context(), *claim.Request)
	if err != nil || material.Work.Role != "maestro-conductor" || material.WorkUnit.Investigation.Source.Run != stop.RunID {
		t.Fatalf("ordinary Conductor material: %+v %v", material, err)
	}
}

func TestInvestigationDoesNotReleaseUnknownSourceEffect(t *testing.T) {
	b := prerequisiteBundle()
	b.Tasks[0].Workflow.Development.ConflictAnalysis.InvestigateStops = true
	r, c := prerequisiteBlockedBundle(t, b)
	c.Class, c.EffectState, c.Reason = "effect_unknown", "unknown", "uncertain original operation"
	c.Stop, c.Prerequisite = nil, nil
	if _, err := r.Settle(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	a, err := r.RequestInvestigation(t.Context(), InvestigationRequest{Project: c.Project, Source: c.RunID, CommandID: "inspect-unknown"})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: b.ID, CommandID: "claim-independent-investigation"})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != a.WorkUnit {
		t.Fatal(claim, err)
	}
	var held int
	if err = r.store.db.QueryRow(`SELECT count(*) FROM flow_claims WHERE run_id=? AND state='quarantined'`, c.RunID).Scan(&held); err != nil || held != 1 {
		t.Fatal("source effect hold released", held, err)
	}
	if _, err = r.ResumeParked(t.Context(), ResumeParkedCommand{Project: c.Project, CommandID: "unsafe-resume", ExpectedRun: c.RunID}); err == nil {
		t.Fatal("unknown source resumed")
	}
}

func TestInvestigationAcceptedGuidanceResumesOriginalWork(t *testing.T) {
	r, c, source := acceptedInvestigationFixture(t, nil)
	decision, err := r.ApplyInvestigation(t.Context(), c)
	if err != nil || !decision.Resumed {
		t.Fatal(decision, err)
	}
	if again, err := r.ApplyInvestigation(t.Context(), c); err != nil || again != decision {
		t.Fatal("replay", again, err)
	}
	next, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: source.Goal, CommandID: "continue"})
	if err != nil || next.Request == nil || next.Request.WorkUnit == source.WorkUnit || next.Request.ContinuationRun != source.Run {
		t.Fatal(next, err)
	}
	m, err := r.ReadClaimMaterial(t.Context(), *next.Request)
	if err != nil || m.WorkUnit.SourceWork != source.WorkUnit || m.WorkUnit.InvestigationContinuation == nil || m.WorkUnit.InvestigationContinuation.Artifact != c.Artifact {
		t.Fatal(m, err)
	}
}

func TestInvestigationContinuationStopRetainsIncident(t *testing.T) {
	r, c, source := acceptedInvestigationFixture(t, nil)
	if _, err := r.ApplyInvestigation(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: source.Goal, CommandID: "continue-then-stop"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	stop := successResult(*claim.Request)
	stop.CommandID, stop.ResultID = "continued-stop", "continued-stop"
	stop.Class, stop.Outcome, stop.Outputs = "parked", "", nil
	stop.Reason, stop.Stop = "work_blocked", source.Stop
	stop.Checkpoint = []byte("continued checkpoint")
	stop.RemainingWork = "continue B"
	if _, err = r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	items, err := r.QueryInvestigations(t.Context(), c.Project)
	if err != nil || len(items) != 2 {
		t.Fatal(items, err)
	}
	current := 0
	for _, item := range items {
		if item.Current {
			current++
		}
		if item.Source.Run == stop.RunID && (item.Source.Incident != source.Incident || item.Source.ParentRun != source.Run) {
			t.Fatal("causal incident lost", item)
		}
	}
	if current != 1 {
		t.Fatal("current source not distinguished from history", items)
	}
}

func acceptedInvestigationFixture(t *testing.T, change func(*InvestigationPlan), actions ...string) (Root, InvestigationCommand, InvestigationSource) {
	t.Helper()
	b := prerequisiteBundle()
	b.Tasks[0].Workflow.Development.ConflictAnalysis.InvestigateStops = true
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
	a, err := r.RequestInvestigation(t.Context(), InvestigationRequest{Project: stop.Project, Source: stop.RunID, CommandID: "analysis"})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: stop.Project, Goal: items[0].Source.Goal, CommandID: "analysis-claim"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	material, err := r.ReadClaimMaterial(t.Context(), *claim.Request)
	if err != nil {
		t.Fatal(err)
	}
	p := InvestigationPlan{Source: stop.RunID, ResultDigest: items[0].Source.ResultDigest, ExpectedWorkflowRun: a.WorkflowRun, Guidance: "use the original specification", ResumeCondition: InvestigationResumeCondition{Input: "specification", Digest: material.Inputs["specification"].Digest}, Evidence: []string{claim.Request.Inputs["specification"].ID}}
	if change != nil {
		change(&p)
	}
	action := "continue_work"
	if len(actions) != 0 {
		action = actions[0]
	}
	raw, _ := json.Marshal(struct {
		Action        string
		Investigation InvestigationPlan
	}{action, p})
	result := successResult(*claim.Request)
	result.CommandID, result.ResultID = "analysis-result", "analysis-result"
	result.Outcome = "analyzed"
	result.Outputs = []ArtifactOutput{{Port: "repair_proposal", Type: "repair_proposal", Payload: raw, Digest: sha256.Sum256(raw)}}
	receipt, err := r.Settle(t.Context(), result)
	if err != nil {
		t.Fatal(err)
	}
	c := InvestigationCommand{Project: stop.Project, Source: stop.RunID, CommandID: "apply", AnalysisRun: claim.Request.RunID, Artifact: receipt.Artifacts["repair_proposal"].ID, Digest: sha256.Sum256(raw)}
	return r, c, items[0].Source
}

func TestInvestigationRejectsUnverifiedPlansAndReplans(t *testing.T) {
	for name, change := range map[string]func(*InvestigationPlan){
		"false resume predicate":       func(p *InvestigationPlan) { p.ResumeCondition.Digest[0]++ },
		"unsupported resume predicate": func(p *InvestigationPlan) { p.ResumeCondition.Input = "external-verification" },
		"stale revision":               func(p *InvestigationPlan) { p.ExpectedWorkflowRun += "-foreign" },
		"wrong source":                 func(p *InvestigationPlan) { p.Source = "foreign-run" },
		"changed result":               func(p *InvestigationPlan) { p.ResultDigest[0]++ },
		"foreign evidence":             func(p *InvestigationPlan) { p.Evidence = []string{"foreign-artifact"} },
		"no evidence":                  func(p *InvestigationPlan) { p.Evidence = nil },
	} {
		t.Run(name, func(t *testing.T) {
			r, c, source := acceptedInvestigationFixture(t, change)
			d, err := r.ApplyInvestigation(t.Context(), c)
			if err != nil || d.Resumed || d.Action != "revise_plan" {
				t.Fatal(d, err)
			}
			if replay, err := r.ApplyInvestigation(t.Context(), c); err != nil || replay != d {
				t.Fatal("rejected replay", replay, err)
			}
			state, err := r.QueryRuntime(t.Context(), c.Project, source.Goal)
			if err != nil || state.Snapshot.Units[source.WorkUnit].State != WorkParked {
				t.Fatal("source escaped", err)
			}
			replan := ReplanInvestigationCommand{Project: c.Project, CommandID: "replan", Source: c.Source, ExpectedRun: c.AnalysisRun}
			a, err := r.ReplanInvestigation(t.Context(), replan)
			if err != nil || a.Generation != 2 {
				t.Fatal(a, err)
			}
			if replay, err := r.ReplanInvestigation(t.Context(), replan); err != nil || replay != a {
				t.Fatal(replay, err)
			}
			assertInvestigationReplanClaim(t, r, c, source, a, d)
		})
	}
}

func TestInvestigationRecordsFreshRecoveryForLostResponseReplay(t *testing.T) {
	r, c, source := acceptedInvestigationFixture(t, nil)
	c.OwnerObservation = [32]byte{9}
	recovery := TaskCompletionRecoveryReceipt{Kind: "task_completion_restart", Reference: "completion:path", SourceRun: source.Run}
	decision, err := r.RecordInvestigationRecovery(t.Context(), c, "fresh_work", "owner evidence selected fresh Task execution", recovery)
	if err != nil || decision.Action != "fresh_work" || decision.Recovery != recovery.Reference || decision.Resumed {
		t.Fatal(decision, err)
	}
	if replay, found, err := r.InvestigationReceiptFor(t.Context(), c); err != nil || !found || replay != decision {
		t.Fatal("fresh recovery receipt was not replayable", replay, found, err)
	}
}

func TestInvestigationRecordsOwnerWaitUntilEvidenceChanges(t *testing.T) {
	r, c, _ := acceptedInvestigationFixture(t, nil)
	c.OwnerObservation = [32]byte{4}
	decision, err := r.RecordInvestigationRecovery(t.Context(), c, "observe", "studio_owner_evidence_unavailable", TaskCompletionRecoveryReceipt{})
	if err != nil || decision.Action != "observe" || decision.OwnerObservation != c.OwnerObservation || decision.Resumed {
		t.Fatal(decision, err)
	}
}

func TestInvestigationOwnerEvidenceChangeAllowsOneReplan(t *testing.T) {
	r, c, _ := acceptedInvestigationFixture(t, nil)
	c.OwnerObservation = [32]byte{4}
	if _, err := r.RecordInvestigationRecovery(t.Context(), c, "observe", "studio_owner_evidence_unavailable", TaskCompletionRecoveryReceipt{}); err != nil {
		t.Fatal(err)
	}
	next, err := r.ReplanInvestigation(t.Context(), ReplanInvestigationCommand{Project: c.Project, Source: c.Source, ExpectedRun: c.AnalysisRun, CommandID: "owner-evidence-replan", OwnerChanged: true})
	if err != nil || next.Generation != 2 {
		t.Fatal(next, err)
	}
	if replay, err := r.ReplanInvestigation(t.Context(), ReplanInvestigationCommand{Project: c.Project, Source: c.Source, ExpectedRun: c.AnalysisRun, CommandID: "owner-evidence-replan", OwnerChanged: true}); err != nil || replay != next {
		t.Fatal(replay, err)
	}
}

func TestInvestigationDuplicateWaitStartsAnalysisOnlyAfterOwnerChange(t *testing.T) {
	b := prerequisiteBundle()
	b.Tasks[0].Workflow.Development.ConflictAnalysis.InvestigateStops = true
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
	c := InvestigationCommand{Project: stop.Project, Source: stop.RunID, CommandID: "duplicate-wait", Disposition: "observe", OwnerObservation: [32]byte{3}, ApplyObservation: [32]byte{4}}
	decision, err := r.RecordInvestigationRecovery(t.Context(), c, "observe", "equivalent incident waits for owner change", TaskCompletionRecoveryReceipt{})
	if err != nil || decision.Action != "observe" {
		t.Fatal(decision, err)
	}
	next, err := r.ReplanInvestigation(t.Context(), ReplanInvestigationCommand{Project: c.Project, Source: c.Source, ExpectedRun: c.Source, CommandID: "duplicate-wake", OwnerChanged: true})
	if err != nil || next.Generation != 1 || next.Source != c.Source {
		t.Fatal(next, err)
	}
}

func assertInvestigationReplanClaim(t *testing.T, r Root, c InvestigationCommand, source InvestigationSource, a InvestigationReceipt, d InvestigationDecision) {
	q, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: source.Goal, CommandID: "replan-claim"})
	if err != nil || q.Request == nil || q.Request.WorkUnit != a.WorkUnit {
		t.Fatal(q, err)
	}
	m, err := r.ReadClaimMaterial(t.Context(), *q.Request)
	if err != nil || m.WorkUnit.Investigation.Correction != d.Reason {
		t.Fatal("rejection not delivered", m, err)
	}
}
