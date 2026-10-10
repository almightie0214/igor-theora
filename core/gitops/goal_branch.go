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

// PrepareGoalDesign builds an unpublished initial head from the selected commit.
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
	if err := r.designIndex(ctx, path, rel); err != nil {
		return "", err
	}
	if err := writeGoalDesign(path, rel, body); err != nil {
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

// designIndex rejects tracked links even on checkouts with core.symlinks=false.
// Such entries look like ordinary files to the filesystem, but are still links
// in the design's source tree and must not be replaced with design contents.
func (r *Repo) designIndex(ctx context.Context, path, rel string) error {
	out, err := r.run(ctx, path, nil, nil, "--literal-pathspecs", "ls-files", "--stage", "-z", "--", "docs", "docs/design", rel)
	if err != nil {
		return err
	}
	for _, entry := range nulNames(out) {
		header, name, _ := strings.Cut(entry, "\t")
		if name != "docs" && name != "docs/design" && name != rel {
			continue
		}
		if strings.HasPrefix(header, "120000 ") {
			return errors.New("design path must not contain tracked links")
		}
	}
	return nil
}

// Root confines operations even if a path changes after inspection. Replacing
// the file also avoids truncating an existing hard link or a swapped symlink.
func writeGoalDesign(path, rel, body string) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, dir := range []string{"docs", "docs/design"} {
		info, err := root.Lstat(dir)
		if os.IsNotExist(err) {
			err = root.Mkdir(dir, 0700)
		} else if err == nil && !info.IsDir() {
			return errors.New("design parent must be a directory without links")
		}
		if err != nil {
			return err
		}
	}
	info, err := root.Lstat(rel)
	if err == nil && !info.Mode().IsRegular() {
		return errors.New("design file must be regular without links")
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	const draft = "docs/design/.goal-design-new"
	file, err := root.OpenFile(draft, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(draft)
	_, writeErr := file.WriteString(body)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return root.Rename(draft, rel)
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
