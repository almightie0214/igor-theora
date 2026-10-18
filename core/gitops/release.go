package gitops

import (
	"context"
	"errors"
	"strings"
)

func (r *Repo) releaseCommand(ctx context.Context, args ...string) (CommandResult, error) {
	result, truncated, err := r.executeCommand(ctx, r.path, nil, nil, outputLimit/2, args...)
	if err == nil && truncated {
		err = errors.New("git output exceeded capture limit")
	}
	return result, err
}

// Fetch updates remote-tracking refs without checking out the main branch.
func (r *Repo) Fetch(ctx context.Context, remote, branch string) (CommandResult, error) {
	if remote == "" || strings.HasPrefix(remote, "-") {
		return CommandResult{ExitCode: -1}, errors.New("fetch remote is empty or starts with an option")
	}
	if err := revisionArgument(branch); err != nil {
		return CommandResult{ExitCode: -1}, err
	}
	if err := r.checkRef(ctx, branch); err != nil {
		return CommandResult{ExitCode: -1}, err
	}
	return r.releaseCommand(ctx, "fetch", "--", remote, branch)
}

// Release comparisons take a ref name or full object id, never revision syntax.
func revisionArgument(value string) error {
	if value == "" || strings.HasPrefix(value, "-") || strings.HasPrefix(value, "+") ||
		strings.Contains(value, "..") || strings.Contains(value, "@{") ||
		strings.ContainsAny(value, " ~^:?*[\\\t\r\n") {
		return errors.New("expected a ref name or object id")
	}
	return nil
}
