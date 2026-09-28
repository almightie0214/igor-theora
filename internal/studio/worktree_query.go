package studio

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// ReadPreparationWorkspace resolves an owner identity from a verified candidate
// under the trusted allocation root. It never allocates or adopts a checkout.
func ReadPreparationWorkspace(ctx context.Context, root, repo string, p ImplementationProvenance) (WorktreeReceipt, error) {
	if !strings.HasPrefix(p.WorktreeOwner, "studio-worktree-") || filepath.Base(p.WorktreeOwner) != p.WorktreeOwner {
		return WorktreeReceipt{}, ErrConflict
	}
	w, err := ReadWorktreeReceipt(ctx, filepath.Join(root, p.WorktreeOwner, "source"))
	if err != nil {
		return w, err
	}
	if w.GitRepository != repo || candidateProvenance(w) != p {
		return WorktreeReceipt{}, ErrConflict
	}
	return w, nil
}

// ReadWorktreeReceipt accepts a path already selected by trusted configuration or
// a Studio manifest. The on-disk record and live Git ownership are revalidated.
func ReadWorktreeReceipt(ctx context.Context, path string) (WorktreeReceipt, error) {
	w, _, err := readWorktreeReceiptObservation(ctx, path)
	return w, err
}

func readWorktreeReceiptObservation(ctx context.Context, path string) (WorktreeReceipt, string, error) {
	var w WorktreeReceipt
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(path), "receipt.json"))
	if err != nil {
		return w, "receipt_missing", err
	}
	if err = json.Unmarshal(raw, &w); err != nil {
		return w, "receipt_invalid", err
	}
	if w.Path != path {
		return WorktreeReceipt{}, "ownership_stale", ErrConflict
	}
	if _, err = os.Stat(path); err != nil {
		return WorktreeReceipt{}, "workspace_path_missing", err
	}
	if err = ValidateWorktreeReceipt(ctx, w); err != nil {
		return WorktreeReceipt{}, "ownership_stale", err
	}
	return w, "", nil
}
