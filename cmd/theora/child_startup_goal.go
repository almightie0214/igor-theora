package main

import (
	"context"
)

func childStartupGoal(ctx context.Context, project, revision string, repo interface {
	CommitExists(context.Context, string) (bool, error)
}) error {
	parent, err := readParentState(project)
	if err != nil {
		return err
	}
	if parent.ReplaceFailed == nil {
		return nil
	}
	if revision == "" {
		return nil
	}
	exists, err := repo.CommitExists(ctx, revision)
	if err != nil || !exists {
		return err
	}
	failure := parent.ReplaceFailed
	return addStartupGoal(ctx, project, failure.Binary, failure.Revision, failure.Exit, []byte(failure.Stderr))
}
