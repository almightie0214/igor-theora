package gitops

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

func (r *Repo) releaseCommand(ctx context.Context, args ...string) (CommandResult, error) {
	result, truncated, err := r.executeCommand(ctx, r.path, nil, nil, outputLimit/2, args...)
	if err == nil && truncated {
		err = errors.New("git output exceeded capture limit")
	}
	return result, err
}

// DeleteGoalBranch removes a landed Goal only after checking main ancestry.
func (r *Repo) DeleteGoalBranch(ctx context.Context, remote, goal, commit string) error {
	branch := "goal/" + goal
	if err := r.checkRef(ctx, branch); err != nil {
		return err
	}
	if err := commitID(commit); err != nil {
		return err
	}
	main, err := r.RemoteHead(ctx, remote, r.branch)
	if err != nil {
		return err
	}
	yes, err := r.IsAncestor(ctx, commit, main)
	if err != nil {
		return err
	}
	if !yes {
		return errors.New("landed commit is not on main")
	}
	refspec := ":refs/heads/" + branch
	_, remoteErr := r.run(ctx, r.path, nil, pushEnvironment(), "push", "--", remote, refspec)
	// Check again before local deletion; never discard a Goal that moved.
	head, exists, err := r.BranchHead(ctx, branch)
	if err != nil {
		return errors.Join(remoteErr, err)
	}
	if !exists {
		return remoteErr
	}
	yes, err = r.IsAncestor(ctx, head, main)
	if err != nil {
		return errors.Join(remoteErr, err)
	}
	if !yes {
		return errors.Join(remoteErr, errors.New("Goal branch changed after landing"))
	}
	_, localErr := r.run(ctx, r.path, nil, nil, "branch", "-D", "--", branch)
	return errors.Join(remoteErr, localErr)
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

func (r *Repo) MergeBase(ctx context.Context, a, b string) (string, CommandResult, error) {
	if err := revisionArguments(a, b); err != nil {
		return "", CommandResult{ExitCode: -1}, err
	}
	run, err := r.releaseCommand(ctx, "merge-base", "--", a, b)
	if err != nil {
		return "", run, err
	}
	base := strings.TrimSpace(run.Stdout)
	if err := commitID(base); err != nil {
		return "", run, fmt.Errorf("git merge-base output: %w", err)
	}
	return base, run, nil
}

func (r *Repo) RevList(ctx context.Context, from, to string) ([]string, CommandResult, error) {
	if err := revisionArguments(from, to); err != nil {
		return nil, CommandResult{ExitCode: -1}, err
	}
	run, err := r.releaseCommand(ctx, "rev-list", from+".."+to)
	if err != nil {
		return nil, run, err
	}
	commits := strings.Fields(run.Stdout)
	for _, id := range commits {
		if err := commitID(id); err != nil {
			return nil, run, fmt.Errorf("git rev-list output: %w", err)
		}
	}
	return commits, run, nil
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

func revisionArguments(a, b string) error {
	if err := revisionArgument(a); err != nil {
		return err
	}
	return revisionArgument(b)
}
