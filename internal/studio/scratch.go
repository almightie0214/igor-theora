package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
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
	if err = sealScratch(ctx, path, identity, authorize); err != nil {
		return "", err
	}
	return path, nil
}

type scratchReceipt struct {
	Path, Run, Identity string
}

func sealScratch(ctx context.Context, path, run string, authorize func(context.Context, string) error) error {
	identity, err := integrationDirectoryIdentity(path)
	if err != nil {
		return err
	}
	if err = authorize(ctx, path); err != nil {
		return err
	}
	if err = validateScratchIdentity(path, identity); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	raw, err := json.Marshal(scratchReceipt{Path: path, Run: run, Identity: identity})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(path, ".studio-scratch.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	return errors.Join(err, f.Sync(), f.Close())
}

// ReopenScratch consumes a completed allocation owned by the same logical Run.
// A directory's presence or a copied receipt does not establish that identity.
func ReopenScratch(ctx context.Context, root, run string, authorize func(context.Context, string) error) (string, error) {
	path, err := PlanScratch(root, run)
	if err != nil || authorize == nil {
		return "", errors.Join(ErrConflict, err)
	}
	physical, err := physicalDirectory(path)
	if err != nil || physical != path {
		return "", errors.Join(ErrConflict, err)
	}
	raw, err := os.ReadFile(filepath.Join(path, ".studio-scratch.json"))
	if err != nil {
		return "", err
	}
	var receipt scratchReceipt
	if json.Unmarshal(raw, &receipt) != nil || receipt.Path != path || receipt.Run != run || receipt.Identity == "" {
		return "", ErrConflict
	}
	if err = authorize(ctx, path); err != nil {
		return "", err
	}
	if err = validateScratchIdentity(path, receipt.Identity); err != nil {
		return "", err
	}
	return path, nil
}

func validateScratchIdentity(path, identity string) error {
	physical, err := physicalDirectory(path)
	if err != nil || physical != path {
		return errors.Join(ErrConflict, err)
	}
	current, err := integrationDirectoryIdentity(path)
	if err != nil || current != identity {
		return errors.Join(ErrConflict, err)
	}
	return nil
}
