package gitops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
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

func validNumericSeq(s string) bool {
	if len(s) == 0 || s[0] < '1' || s[0] > '9' {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	n, err := strconv.Atoi(s)
	return err == nil && n > 0
}

func validGoalID(goal string) bool {
	rest, ok := strings.CutPrefix(goal, "G-")
	return ok && validNumericSeq(rest)
}

func validTaskID(task string) bool {
	rest, ok := strings.CutPrefix(task, "T-")
	return ok && validNumericSeq(rest)
}

func validTaskBranch(branch string) bool {
	parts := strings.Split(branch, "/")
	if len(parts) != 4 || parts[0] != "theora" || !validGoalID(parts[1]) || !validTaskID(parts[2]) {
		return false
	}
	attempt, ok := strings.CutPrefix(parts[3], "a")
	return ok && validNumericSeq(attempt)
}

// CommitWiki names its goals in a trailer, so it validates them here.
func designGoalID(goal string) error {
	if !validGoalID(goal) {
		return errors.New("goal id must match G-<n>")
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
