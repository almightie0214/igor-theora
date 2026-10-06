package gitops

import (
	"context"
	"errors"
	"os/exec"
)

// IsAncestor tests commit reachability. Exit 1 means false, not a Git failure.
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
