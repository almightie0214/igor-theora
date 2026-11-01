package gitops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func (r *Repo) IntegrationHead(ctx context.Context) (string, error) {
	remote, _, err := r.Upstream(ctx, r.branch)
	if err != nil {
		return "", err
	}
	if remote != "" {
		return r.RemoteHead(ctx, remote, r.branch)
	}
	return r.Head(ctx)
}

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

// CommitWiki names its goals in a trailer, so it validates them here.
func designGoalID(goal string) error {
	if goal == "" || strings.ContainsAny(goal, "/\\\\ \t\r\n") || strings.HasPrefix(goal, "-") || goal == "." || goal == ".." {
		return errors.New("goal id")
	}
	return nil
}

func (r *Repo) PrepareGoalDesign(ctx context.Context, start string) (string, error) {
	if err := commitID(start); err != nil {
		return "", err
	}
	path, err := r.treePath(filepath.Join(r.path, ".theora", "worktrees", "integration"))
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(path + ".owner"); err == nil {
		if err := r.removeTree(ctx, path, ""); err != nil {
			return "", err
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	err = r.createTree(ctx, path, "", "worktree", "add", "--detach", path, start)
	return path, err
}
