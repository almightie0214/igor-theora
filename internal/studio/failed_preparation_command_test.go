package studio

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestFailedPreparationCommandRetainsPhysicalTargetPin(t *testing.T) {
	c, port, _ := candidateFixture(t, "conflict")
	_, err := PrepareCandidate(context.Background(), c, port)
	var failure *PreparationFailure
	if !errors.As(err, &failure) {
		t.Fatal("missing conflict", err)
	}
	read, err := ReadPreparationFailureCommand(context.Background(), c.Workspace.GitRepository, failure.Reference)
	if err != nil || !reflect.DeepEqual(read, c) {
		t.Fatal("original command not retained", err)
	}
	different := candidateTargetFixture(t, c.Workspace.GitRepository, c.IntegrationBranchRef)
	if different.RepositoryRefKey != read.IntegrationGitTarget.RepositoryRefKey || different.BranchRef != read.IntegrationGitTarget.BranchRef || different == read.IntegrationGitTarget {
		t.Fatal("fixture did not change physical target only")
	}
	changed := read
	changed.IntegrationGitTarget = different
	if _, err = ReadPreparationFailure(context.Background(), changed); err == nil {
		t.Fatal("same alias accepted a different physical target")
	}
	again, err := ReadPreparationFailureCommand(context.Background(), c.Workspace.GitRepository, failure.Reference)
	if err != nil || again.IntegrationGitTarget != read.IntegrationGitTarget {
		t.Fatal("target observation changed owner intent", err)
	}
}
