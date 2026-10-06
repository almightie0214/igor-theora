package gitops

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

// CommitExists accepts only a full object id naming a commit in this repository.
func (r *Repo) CommitExists(ctx context.Context, revision string) (bool, error) {
	if err := commitID(revision); err != nil {
		return false, nil
	}
	out, err := r.run(ctx, r.path, nil, nil, "cat-file", "-t", revision)
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(out)) == "commit", nil
}

// BuildChanged restricts the diff at Git, so unrelated large changes cannot
// exhaust the output budget or cause a rebuild.
func (r *Repo) BuildChanged(ctx context.Context, revision, head string) (bool, error) {
	if _, err := diffRange(revision, head); err != nil {
		return false, err
	}
	out, _, err := r.execute(ctx, r.path, nil, nil, 1, "diff", "--name-only", "--no-renames", "-z", revision, head, "--", "core", "cmd/theora", "go.mod", "go.sum")
	return len(out) != 0, err
}
