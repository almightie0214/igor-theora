package flow

import (
	"testing"
	"time"
)

func TestInvestigationOwnerObservationSeparatesIncidentFromApplySource(t *testing.T) {
	first := InvestigationSource{Incident: "incident", Run: "run-one", Reason: "runtime_source_missing", RemainingWork: "continue", EffectState: "settled", ResultDigest: [32]byte{1}, CheckpointDigest: [32]byte{2}}
	second := first
	second.Run, second.ResultDigest = "run-two", [32]byte{9}
	firstOwner := investigationOwnerObservation([]InvestigationOwnerEvidence{investigationFlowOwnerEvidence(first)})
	secondOwner := investigationOwnerObservation([]InvestigationOwnerEvidence{investigationFlowOwnerEvidence(second)})
	if firstOwner != secondOwner {
		t.Fatal("replacement Run changed semantic owner observation")
	}
	firstApply := commandDigest("apply-owner", []any{first.Run, first.ResultDigest, firstOwner})
	secondApply := commandDigest("apply-owner", []any{second.Run, second.ResultDigest, secondOwner})
	if firstApply == secondApply {
		t.Fatal("exact apply source was not fenced")
	}
}

func TestInvestigationNonResumingActionsAndObservationWake(t *testing.T) {
	for _, action := range []string{"observe", "user_decision"} {
		t.Run(action, func(t *testing.T) {
			r, c, source := acceptedInvestigationFixture(t, nil, action)
			decision, err := r.ApplyInvestigation(t.Context(), c)
			if err != nil || decision.Resumed || decision.Action != action {
				t.Fatal(decision, err)
			}
			if replay, err := r.ApplyInvestigation(t.Context(), c); err != nil || replay != decision {
				t.Fatal("decision replay", replay, err)
			}
			state, err := r.QueryRuntime(t.Context(), c.Project, source.Goal)
			if err != nil || state.Snapshot.Nodes[source.Node].State != NodeParked {
				t.Fatal("non-resuming plan released source", err)
			}
			items, err := r.QueryInvestigationNotifications(t.Context(), c.Project)
			if err != nil {
				t.Fatal(err)
			}
			if action == "user_decision" {
				if len(items) != 0 {
					t.Fatal("terminal history polled")
				}
				return
			}
			assertInvestigationObserveWake(t, r, c, items)
		})
	}
}

func assertInvestigationObserveWake(t *testing.T, r Root, c InvestigationCommand, items []InvestigationQuery) {
	t.Helper()
	if len(items) != 1 || items[0].WakeReady {
		t.Fatal("observe immediately retried", items)
	}
	command := ReplanInvestigationCommand{Project: c.Project, Source: c.Source, ExpectedRun: c.AnalysisRun, CommandID: "no-change", ExpectedObservation: items[0].Observation}
	if _, err := r.ReplanInvestigation(t.Context(), command); err == nil {
		t.Fatal("unchanged observation retried")
	}
	r = reopenInvestigationObservation(t, r, c, items[0].Observation)
	changeInvestigationObservation(t, r, c.Project)
	items, err := r.QueryInvestigationNotifications(t.Context(), c.Project)
	if err != nil || len(items) != 1 || !items[0].WakeReady {
		t.Fatal("owner change not observable", items, err)
	}
	command.CommandID, command.ExpectedObservation = "changed", items[0].Observation
	receipt, err := r.ReplanInvestigation(t.Context(), command)
	if err != nil || receipt.Generation != 2 {
		t.Fatal(receipt, err)
	}
	if replay, err := r.ReplanInvestigation(t.Context(), command); err != nil || replay != receipt {
		t.Fatal("duplicate wake", replay, err)
	}
}

func changeInvestigationObservation(t *testing.T, r Root, project ProjectKey) {
	t.Helper()
	caller := ExecutionPolicyCaller{Project: project, Principal: "operator", Operator: true, AuthorityRevision: "current", CrewCeiling: ExecutionLimits{}, ProjectCeiling: ExecutionLimits{}}
	policy, err := r.QueryExecutionPolicy(t.Context(), caller, project, 0)
	if err != nil {
		t.Fatal(err)
	}
	caller.CrewCeiling, caller.ProjectCeiling = policy.Limits, policy.Limits
	q, err := r.QueryExecutionControl(t.Context(), caller, project)
	if err != nil {
		t.Fatal(err)
	}
	c := SetExecutionPausedCommand{Project: project, CommandID: "observe-pause", ExpectedRevision: q.Control.Revision, ExpectedScopeRevision: q.ScopeRevision, Paused: true, Reason: "explicit observation change"}
	receipt, err := r.SetExecutionPaused(t.Context(), caller, c)
	if err != nil {
		t.Fatal(err)
	}
	c.CommandID, c.ExpectedRevision, c.Paused = "observe-unpause", receipt.Revision, false
	if _, err = r.SetExecutionPaused(t.Context(), caller, c); err != nil {
		t.Fatal(err)
	}
}

func reopenInvestigationObservation(t *testing.T, r Root, c InvestigationCommand, observation [32]byte) Root {
	r.Shutdown()
	r = reopenDevelopmentDatabase(t, r)
	if err := r.Initialize(t.Context(), RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	unchanged, err := r.QueryInvestigationNotifications(t.Context(), c.Project)
	if err != nil || len(unchanged) != 1 || unchanged[0].WakeReady || unchanged[0].Observation != observation {
		t.Fatal("restart invented an observation change", err)
	}
	return r
}
