package gitops

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Compare candidates outlive task branches and must never overlap integration refs.
func (r *Repo) CompareRef(ctx context.Context, goal, task, commit string) (string, error) {
	if !validGoalID(goal) || !validTaskID(task) {
		return "", errors.New("compare ref requires G-<n> and T-<m>")
	}
	ref := "refs/theora-compare/" + goal + "/" + task
	if _, err := r.run(ctx, r.path, nil, nil, "check-ref-format", ref); err != nil {
		return "", fmt.Errorf("compare ref name: %w", err)
	}
	if commit != "" {
		if err := commitID(commit); err != nil {
			return "", err
		}
		kind, err := r.run(ctx, r.path, nil, nil, "cat-file", "-t", commit)
		if err != nil {
			return "", fmt.Errorf("compare candidate: %w", err)
		}
		if strings.TrimSpace(string(kind)) != "commit" {
			return "", errors.New("compare candidate must be a commit object")
		}
		_, err = r.run(ctx, r.path, nil, nil, "update-ref", "--no-deref", ref, commit)
		return commit, err
	}
	out, err := r.run(ctx, r.path, nil, nil, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return "", nil
		}
		return "", err
	}
	id := strings.TrimSpace(string(out))
	return id, commitID(id)
}
