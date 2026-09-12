package studio

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
)

// PlanScratch is pure and grants no execution authority. Flow can reserve its
// exact returned path before Studio performs allocation.
func PlanScratch(root, identity string) (string, error) {
	if !filepath.IsAbs(root) || !validKey(identity) {
		return "", ErrConflict
	}
	return filepath.Join(root, fmt.Sprintf("run-%x", sha256.Sum256([]byte(identity)))), nil
}

func AllocateScratch(ctx context.Context, root, identity string, authorize func(context.Context, string) error) (string, error) {
	path, err := PlanScratch(root, identity)
	if err != nil {
		return "", err
	}
	if authorize == nil {
		return "", ErrConflict
	}
	if err = authorize(ctx, path); err != nil {
		return "", err
	}
	if err = os.Mkdir(path, 0700); err != nil {
		return "", err
	}
	return path, nil
}
