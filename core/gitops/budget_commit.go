package gitops

import (
	"context"
	"errors"
	"os"
	"strings"
)

// CommitBudget writes only the global limits in the owned integration worktree.
func (r *Repo) CommitBudget(ctx context.Context, worktree string, data []byte, message string) (string, error) {
	path, err := r.integrationDesignTree(ctx, worktree)
	if err != nil {
		return "", err
	}
	const rel = "theora.budget.json"
	out, err := r.run(ctx, path, nil, nil, "--literal-pathspecs", "ls-files", "--stage", "-z", "--", rel)
	if err != nil {
		return "", err
	}
	for _, entry := range nulNames(out) {
		if strings.HasPrefix(entry, "120000 ") {
			return "", errors.New("budget file must not be a tracked link")
		}
	}
	if err := writeBudgetFile(path, data); err != nil {
		return "", err
	}
	if _, err := r.run(ctx, path, nil, nil, "add", "--", rel); err != nil {
		return "", err
	}
	if _, err := r.run(ctx, path, nil, nil, "-c", "user.name=Theora Implementer", "-c", "user.email=theora@local", "commit", "-q", "-m", message, "--", rel); err != nil {
		return "", err
	}
	out, err = r.run(ctx, path, nil, nil, "rev-parse", "HEAD")
	return strings.TrimSpace(string(out)), err
}

func writeBudgetFile(path string, data []byte) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	const rel = "theora.budget.json"
	info, err := root.Lstat(rel)
	if err == nil && !info.Mode().IsRegular() {
		return errors.New("budget file must be regular without links")
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	const draft = ".budget-new"
	file, err := root.OpenFile(draft, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(draft)
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return root.Rename(draft, rel)
}
