package gitops

import (
	"context"
	"fmt"
	"strings"
)

// ErrDirtyCheckout reports paths after Git refused a checkout fast-forward.
type ErrDirtyCheckout struct{ Files []string }

func (e *ErrDirtyCheckout) Error() string {
	return "main_checkout_dirty: " + strings.Join(e.Files, ", ")
}
func (e *ErrDirtyCheckout) Unwrap() error { return ErrMainCheckoutDirty }

func (r *Repo) checkoutFiles(ctx context.Context, path string) ([]string, error) {
	out, err := r.run(ctx, path, nil, nil, "status", "--porcelain", "-z", "--untracked-files=all")
	if err != nil {
		return nil, fmt.Errorf("read checkout status: %w", err)
	}
	records := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	files := make([]string, 0)
	for i := 0; i < len(records); i++ {
		record := records[i]
		if len(record) < 4 {
			continue
		}
		files = append(files, record[3:])
		if strings.ContainsAny(record[:2], "RC") {
			i++
		}
	}
	return files, nil
}

// StashCheckout leaves the user's changes in a stash, including untracked files.
func (r *Repo) StashCheckout(ctx context.Context, message string) error {
	path, checked, err := r.PrimaryCheckout(ctx)
	if err != nil {
		return err
	}
	if !checked {
		return nil
	}
	_, err = r.run(ctx, path, nil, nil, "stash", "push", "--include-untracked", "--message", message)
	if err != nil {
		return fmt.Errorf("stash main checkout: %w", err)
	}
	return nil
}
