package bridge

import (
	"testing"

	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestConflictInvestigationRejectsSameAliasDifferentPhysicalTarget(t *testing.T) {
	original := studio.IntegrationGitTarget{RepositoryRefKey: "target", Kind: "local", GitRepository: "original.git", BranchRef: "refs/heads/main", Identity: "original-pin"}
	scope := studio.ProcessDelegationScope{GitRepository: "source-repo", IntegrationGitTarget: original}
	workspace := studio.WorktreeReceipt{GitRepository: scope.GitRepository}
	preparation := studio.CandidateCommand{IntegrationGitTarget: original}
	if !conflictPhysicalTargetMatches(scope, workspace, preparation) {
		t.Fatal("matching physical target rejected")
	}
	scope.IntegrationGitTarget.GitRepository, scope.IntegrationGitTarget.Identity = "different.git", "different-pin"
	if conflictPhysicalTargetMatches(scope, workspace, preparation) {
		t.Fatal("different physical target authorized by matching alias")
	}
	scope.IntegrationGitTarget = original
	scope.GitRepository = "different-source.git"
	if conflictPhysicalTargetMatches(scope, workspace, preparation) {
		t.Fatal("different source repository authorized")
	}
}
