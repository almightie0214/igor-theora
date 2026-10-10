package gitops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// GoalBranch is refs/heads/goal/<id>. The theora/ prefix belongs to task refs.
func GoalBranch(goal string) (string, error) {
	if goal == "" || strings.Contains(goal, "/") || strings.ContainsAny(goal, " \t") || strings.HasPrefix(goal, "-") {
		return "", errors.New("goal id")
	}
	name := "goal/" + goal
	if err := goalBranchName(name); err != nil {
		return "", err
	}
	return name, nil
}

func goalBranchName(branch string) error {
	if branch == "" || strings.HasPrefix(branch, "-") || strings.ContainsAny(branch, " \t") {
		return errors.New("goal branch name")
	}
	if branch == "theora" || strings.HasPrefix(branch, "theora/") {
		return errors.New("goal branch overlaps task refs")
	}
	return nil
}

// CreateGoalBranch creates refs/heads/<branch> at commit when the branch is absent.
// An existing branch is left unchanged. Names under theora/ are rejected.
func (r *Repo) CreateGoalBranch(ctx context.Context, branch, commit string) (string, error) {
	if err := goalBranchName(branch); err != nil {
		return "", err
	}
	if err := r.checkRef(ctx, branch); err != nil {
		return "", err
	}
	if err := commitID(commit); err != nil {
		return "", err
	}
	head, ok, err := r.BranchHead(ctx, branch)
	if err != nil || ok {
		return head, err
	}
	if _, err := r.run(ctx, r.path, nil, nil, "branch", branch, commit); err != nil {
		return "", err
	}
	return commit, nil
}

// RemoteHead reads refs/remotes/<remote>/<branch> after a fetch.
func (r *Repo) RemoteHead(ctx context.Context, remote, branch string) (string, error) {
	if remote == "" || strings.HasPrefix(remote, "-") || strings.ContainsAny(remote, " \t") {
		return "", errors.New("remote name")
	}
	if err := r.checkRef(ctx, branch); err != nil {
		return "", err
	}
	out, err := r.run(ctx, r.path, nil, nil, "rev-parse", "--verify", "refs/remotes/"+remote+"/"+branch)
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(out))
	if err := commitID(id); err != nil {
		return "", err
	}
	return id, nil
}

// CasBranch moves refs/heads/<branch> only when it still points at expected.
// Goal branches are not checked out, so this does not touch a working tree.
func (r *Repo) CasBranch(ctx context.Context, branch, next, expected string) error {
	if err := r.checkRef(ctx, branch); err != nil {
		return err
	}
	repo, err := r.WithBranch(ctx, branch)
	if err != nil {
		return err
	}
	if err := repo.requireForward(ctx, next, expected); err != nil {
		return err
	}
	_, err = r.run(ctx, r.path, nil, nil, "update-ref", "refs/heads/"+branch, next, expected)
	if err == nil {
		return nil
	}
	actual, ok, readErr := r.BranchHead(ctx, branch)
	if readErr != nil {
		return errors.Join(err, readErr)
	}
	if ok && actual != expected {
		return &ErrBranchMoved{Actual: actual}
	}
	return err
}

// CommitGoalDesign writes docs/design/<goal>.md in the integration worktree and commits it.
func (r *Repo) CommitGoalDesign(ctx context.Context, worktree, goal, body string) (string, error) {
	if _, err := GoalBranch(goal); err != nil {
		return "", err
	}
	if body == "" {
		return "", errors.New("empty design")
	}
	path, err := r.integrationDesignTree(ctx, worktree)
	if err != nil {
		return "", err
	}
	rel := "docs/design/" + goal + ".md"
	full := filepath.Join(path, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
		return "", err
	}
	if err := os.WriteFile(full, []byte(body), 0600); err != nil {
		return "", err
	}
	if _, err := r.run(ctx, path, nil, nil, "add", "--", rel); err != nil {
		return "", err
	}
	status, err := r.run(ctx, path, nil, nil, "status", "--porcelain", "--", rel)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(status)) == "" {
		out, err := r.run(ctx, path, nil, nil, "rev-parse", "HEAD")
		return strings.TrimSpace(string(out)), err
	}
	if _, err := r.run(ctx, path, nil, nil, "-c", "user.name=Theora Implementer", "-c", "user.email=theora@local", "commit", "-q", "-m", "Design "+goal); err != nil {
		return "", err
	}
	out, err := r.run(ctx, path, nil, nil, "rev-parse", "HEAD")
	return strings.TrimSpace(string(out)), err
}

func (r *Repo) integrationDesignTree(ctx context.Context, worktree string) (string, error) {
	path, err := r.treePath(worktree)
	if err != nil {
		return "", err
	}
	if filepath.Base(path) != "integration" {
		return "", errors.New("design commit requires the integration worktree")
	}
	if err := r.ownedTree(ctx, path, ""); err != nil {
		return "", err
	}
	return path, nil
}
