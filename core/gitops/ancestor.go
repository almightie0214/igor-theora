package gitops

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

// CommitsBetween includes every parent path, even when revision and head diverge.
func (r *Repo) CommitsBetween(ctx context.Context, revision, head string) ([]string, error) {
	if err := commitID(revision); err != nil {
		return nil, err
	}
	if err := commitID(head); err != nil {
		return nil, err
	}
	out, err := r.run(ctx, r.path, nil, nil, "rev-list", head, "^"+revision, "--")
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}

func (r *Repo) IsAncestor(ctx context.Context, candidate, head string) (bool, error) {
	if err := commitID(candidate); err != nil {
		return false, err
	}
	if err := commitID(head); err != nil {
		return false, err
	}
	_, err := r.run(ctx, r.path, nil, nil, "merge-base", "--is-ancestor", candidate, head)
	if err == nil {
		return true, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return false, err
}
