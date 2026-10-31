package gitops

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func (r *Repo) treePath(path string) (string, error) {
	return r.treeAreaPath(path, "worktrees")
}

func (r *Repo) treeAreaPath(path, area string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	root := filepath.Join(r.path, ".theora", area)
	parent := filepath.Dir(abs)
	reserved := filepath.Dir(parent)
	if filepath.Base(parent) != area || filepath.Base(reserved) != ".theora" || !samePath(filepath.Dir(reserved), r.path) {
		return "", fmt.Errorf("worktree must be a direct child of .theora/%s", area)
	}
	abs = filepath.Join(root, filepath.Base(abs))
	if err := checkPathLength(abs); err != nil {
		return "", err
	}
	for _, dir := range []string{filepath.Dir(root), root} {
		if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
			return "", fmt.Errorf("create worktree directory: %w", err)
		}
		physical, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return "", err
		}
		if physical != dir {
			return "", errors.New("worktree directory must not traverse a symlink")
		}
	}
	if info, err := os.Lstat(abs); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("worktree path is a symlink")
	}
	return abs, nil
}

func (r *Repo) AddWorktree(ctx context.Context, path, branch, base string) error {
	if branch == "" {
		return r.addDetachedTree(ctx, path, base)
	}
	if !strings.HasPrefix(branch, "theora/") {
		return errors.New("task branch must start with theora/")
	}
	if err := r.checkRef(ctx, branch); err != nil {
		return err
	}
	if err := commitID(base); err != nil {
		return err
	}
	path, err := r.treePath(path)
	if err != nil {
		return err
	}
	if filepath.Base(path) == "integration" {
		return errors.New("integration path is reserved for detached work")
	}
	if exists, err := r.taskBranchExists(ctx, branch); err != nil || exists {
		return cmp.Or(err, errors.New("task branch already exists"))
	}
	return r.createTree(ctx, path, branch, "worktree", "add", "-b", branch, path, base)
}

func (r *Repo) CheckoutDetached(ctx context.Context, path, head string) error {
	path, err := r.treePath(path)
	if err != nil {
		return err
	}
	if err := r.ownedTree(ctx, path, ""); err != nil {
		return err
	}
	if err := commitID(head); err != nil {
		return err
	}
	if _, err := r.run(ctx, path, nil, nil, "checkout", "--force", "--detach", head); err != nil {
		return err
	}
	_, err = r.run(ctx, path, nil, nil, "clean", "-ffdx")
	return err
}

func (r *Repo) taskBranchExists(ctx context.Context, branch string) (bool, error) {
	ref := "refs/heads/" + branch
	out, err := r.run(ctx, r.path, nil, nil, "for-each-ref", "--format=%(refname)", ref)
	return slices.Contains(strings.Fields(string(out)), ref), err
}

// Startup cleanup needs ownership to survive reopening Repo.
func (r *Repo) createTree(ctx context.Context, path, branch string, args ...string) error {
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return errors.New("worktree path already exists or cannot be inspected")
	}
	file, err := os.OpenFile(path+".owner", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("claim worktree: %w", err)
	}
	_, writeErr := file.WriteString(branch)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return errors.Join(err, os.Remove(path+".owner"))
	}
	if _, err := r.run(ctx, r.path, nil, nil, args...); err != nil {
		// Git may have created the task ref before checkout failed or was cancelled.
		return err
	}
	return nil
}

type checkout struct{ path, branch string }

func (r *Repo) checkouts(ctx context.Context) ([]checkout, error) {
	out, err := r.run(ctx, r.path, nil, nil, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	var result []checkout
	for _, field := range strings.Split(string(out), "\x00") {
		if strings.HasPrefix(field, "worktree ") {
			result = append(result, checkout{path: strings.TrimPrefix(field, "worktree ")})
		}
		if strings.HasPrefix(field, "branch ") && len(result) > 0 {
			result[len(result)-1].branch = strings.TrimPrefix(field, "branch ")
		}
	}
	return result, nil
}

func (r *Repo) ownedTree(ctx context.Context, path, branch string) error {
	registered, err := r.treeRegistration(ctx, path, branch)
	if err != nil {
		return err
	}
	if !registered {
		return errors.New("owned worktree registration does not match")
	}
	top, err := r.run(ctx, path, nil, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	if !samePath(path, strings.TrimSpace(string(top))) {
		return errors.New("owned worktree path must equal repository toplevel")
	}
	return nil
}

func (r *Repo) treeRegistration(ctx context.Context, path, branch string) (bool, error) {
	data, err := os.ReadFile(path + ".owner")
	if err != nil {
		return false, fmt.Errorf("read worktree ownership: %w", err)
	}
	if string(data) != branch {
		return false, errors.New("worktree ownership branch mismatch")
	}
	trees, err := r.checkouts(ctx)
	if err != nil {
		return false, err
	}
	want := ""
	if branch != "" {
		want = "refs/heads/" + branch
	}
	registered := false
	for _, tree := range trees {
		matches := samePath(path, tree.path) || strings.EqualFold(filepath.Clean(path), filepath.Clean(tree.path))
		if matches {
			if tree.branch != want {
				return false, errors.New("owned worktree registration branch does not match")
			}
			registered = true
		} else if branch != "" && tree.branch == want {
			return false, errors.New("owned branch is checked out elsewhere")
		}
	}
	return registered, nil
}

// During a move, Git's registration and the owner file can name different branches.
func (r *Repo) Registration(ctx context.Context, path string) (registered, owner string, err error) {
	path, err = r.treePath(path)
	if err != nil {
		return "", "", err
	}
	data, readErr := os.ReadFile(path + ".owner")
	if readErr != nil && !os.IsNotExist(readErr) {
		return "", "", fmt.Errorf("read worktree ownership: %w", readErr)
	}
	branch, ok, err := r.RegisteredBranch(ctx, path)
	if err != nil {
		return "", "", err
	}
	if !ok {
		branch = ""
	}
	return branch, string(data), nil
}

func (r *Repo) RemoveWorktree(ctx context.Context, path, branch string) error {
	if branch == "" {
		return r.removeDetachedTree(ctx, path)
	}
	if !strings.HasPrefix(branch, "theora/") {
		return errors.New("refusing to delete a non-task branch")
	}
	path, err := r.treePath(path)
	if err != nil {
		return err
	}
	return r.removeTree(ctx, path, branch)
}

func (r *Repo) removeRegistered(ctx context.Context, path string) error {
	_, err := r.run(ctx, r.path, nil, nil, "worktree", "remove", "--force", path)
	return err
}

func (r *Repo) removeTree(ctx context.Context, path, branch string) error {
	registered, err := r.treeRegistration(ctx, path, branch)
	if err != nil {
		return err
	}
	if registered {
		if err := r.removeRegistered(ctx, path); err != nil {
			return err
		}
	} else if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return errors.New("unregistered worktree path exists or cannot be inspected")
	}
	if branch != "" {
		if err := r.removeTaskBranch(ctx, branch); err != nil {
			return err
		}
	}
	if err := os.Remove(path + ".owner"); err != nil {
		return fmt.Errorf("remove ownership record: %w", err)
	}
	return nil
}

func (r *Repo) removeTaskBranch(ctx context.Context, branch string) error {
	exists, err := r.taskBranchExists(ctx, branch)
	if err != nil || !exists {
		return err
	}
	_, err = r.run(ctx, r.path, nil, nil, "branch", "-D", branch)
	return err
}

func (r *Repo) PrepareIntegration(ctx context.Context) (string, error) {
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
	head, err := r.Head(ctx)
	if err != nil {
		return "", err
	}
	err = r.createTree(ctx, path, "", "worktree", "add", "--detach", path, head)
	return path, err
}

func (r *Repo) taskTree(ctx context.Context, path string) (string, error) {
	path, err := r.treePath(path)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path + ".owner")
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(string(data), "theora/") {
		return "", errors.New("capture requires a task worktree")
	}
	return path, r.ownedTree(ctx, path, string(data))
}
