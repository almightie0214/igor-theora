package bridge

import (
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestRepairAssessmentRejectsSameAliasDifferentPhysicalTarget(t *testing.T) {
	original := studio.IntegrationGitTarget{RepositoryRefKey: "target", Kind: "local", GitRepository: "original.git", BranchRef: "refs/heads/main", Identity: "original-pin"}
	facts := flow.ConflictRepairFacts{Source: flow.IntegrationConflictNotification{Project: "p", Goal: "g", Task: "t", Identity: "source", IntegrationGitTargetKey: original.RepositoryRefKey, Evidence: flow.IntegrationConflictEvidence{IntegrationBranchRef: original.BranchRef}}, Revision: flow.GraphRevision{ID: "g", Revision: 2, SchemaVersion: 1}, ExecutionPolicy: flow.ExecutionPolicyReceipt{Revision: 1}, WithinScope: true, EffectsSettled: true, RemainingRepairs: 1, IntentDigest: [32]byte{1}, SourceIntentDigest: [32]byte{1}}
	proof := studio.RepairSourceObservation{Manifest: studio.RunManifest{ID: "author"}, EffectsSettled: true, BudgetAvailable: true}
	scope := studio.ProcessDelegationScope{GitRepository: "source-repo", IntegrationGitTarget: original}
	w := studio.WorktreeReceipt{GitRepository: scope.GitRepository}
	assessment := repairAssessmentFacts(facts, flow.ConflictAnalysisQuery{AcceptedRun: "analysis"}, proof, scope, w, original)
	assessment.Head = "observed-head"
	assessment.Allowed = []flow.ConflictRepairAction{flow.ConflictOriginalImplementer}
	command := flow.ConflictRepairCommand{Project: assessment.Project, Goal: assessment.Goal, Task: assessment.Task, Notification: assessment.Notification, ExpectedRevision: assessment.Revision, Target: assessment.Target, ExpectedHead: assessment.Head, AnalysisRun: "analysis", Action: flow.ConflictOriginalImplementer, Assignment: &flow.ConflictFixAssignment{Mode: flow.OriginalImplementerResume, Lineage: assessment.Lineage}}
	if err := validateCurrentRepair(command, assessment); err != nil {
		t.Fatal("matching target rejected", err)
	}
	scope.IntegrationGitTarget.GitRepository, scope.IntegrationGitTarget.Identity = "different.git", "different-pin"
	changed := repairAssessmentFacts(facts, flow.ConflictAnalysisQuery{AcceptedRun: "analysis"}, proof, scope, w, original)
	changed.Head, changed.Allowed = assessment.Head, assessment.Allowed
	if !changed.IntegrationPolicyChange {
		t.Fatal("physical target change hidden by matching alias")
	}
	if err := validateCurrentRepair(command, changed); !errors.Is(err, flow.ErrConflictRepair) {
		t.Fatal("different physical target authorized", err)
	}
}
