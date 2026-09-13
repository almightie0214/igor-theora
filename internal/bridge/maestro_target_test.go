package bridge

import (
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestRepairAssessmentRejectsSameAliasDifferentPhysicalTarget(t *testing.T) {
	original := studio.IntegrationGitTarget{Key: "target", Kind: "local", Repository: "original.git", Ref: "refs/heads/main", Identity: "original-pin"}
	facts := flow.ConflictRepairFacts{Source: flow.IntegrationConflictNotification{Project: "p", Goal: "g", Task: "t", Identity: "source", Target: original.Key, Evidence: flow.IntegrationConflictEvidence{TargetRef: original.Ref}}, Revision: flow.GraphRevision{ID: "g", Revision: 2, SchemaVersion: 1}, ExecutionPolicy: flow.ExecutionPolicyReceipt{Revision: 1}, WithinScope: true, EffectsSettled: true, RemainingRepairs: 1, IntentDigest: [32]byte{1}, SourceIntentDigest: [32]byte{1}}
	proof := studio.RepairSourceObservation{Manifest: studio.RunManifest{ID: "author"}, EffectsSettled: true, BudgetAvailable: true}
	scope := studio.ProcessDelegationScope{Repository: "source-repo", Target: original}
	w := studio.WorktreeReceipt{Repository: scope.Repository}
	assessment := repairAssessmentFacts(facts, flow.ConflictAnalysisQuery{AcceptedRun: "analysis"}, proof, scope, w, original)
	assessment.Head = "observed-head"
	assessment.Allowed = []flow.ConflictRepairAction{flow.ConflictOriginalImplementer}
	command := flow.ConflictRepairCommand{Project: assessment.Project, Goal: assessment.Goal, Task: assessment.Task, Notification: assessment.Notification, ExpectedRevision: assessment.Revision, Target: assessment.Target, ExpectedHead: assessment.Head, AnalysisRun: "analysis", Action: flow.ConflictOriginalImplementer, Assignment: &flow.ConflictFixAssignment{Mode: flow.OriginalImplementerResume, Lineage: assessment.Lineage}}
	if err := validateCurrentRepair(command, assessment); err != nil {
		t.Fatal("matching target rejected", err)
	}
	scope.Target.Repository, scope.Target.Identity = "different.git", "different-pin"
	changed := repairAssessmentFacts(facts, flow.ConflictAnalysisQuery{AcceptedRun: "analysis"}, proof, scope, w, original)
	changed.Head, changed.Allowed = assessment.Head, assessment.Allowed
	if !changed.IntegrationPolicyChange {
		t.Fatal("physical target change hidden by matching alias")
	}
	if err := validateCurrentRepair(command, changed); !errors.Is(err, flow.ErrConflictRepair) {
		t.Fatal("different physical target authorized", err)
	}
}
