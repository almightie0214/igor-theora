package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type gitAllocationIdentity struct {
	Checkout, GitDir, CommonDir, Slot string
}

func identifyGitAllocation(r WorktreeReceipt, slot string) (gitAllocationIdentity, error) {
	var identity gitAllocationIdentity
	for path, target := range map[string]*string{r.Path: &identity.Checkout, r.GitDir: &identity.GitDir, r.CommonDir: &identity.CommonDir, slot: &identity.Slot} {
		physical, err := physicalDirectory(path)
		if err != nil || physical != path {
			return identity, errors.Join(ErrConflict, err)
		}
		*target, err = integrationDirectoryIdentity(path)
		if err != nil {
			return identity, err
		}
	}
	return identity, nil
}

type implementationIndexLock struct {
	Intent   [32]byte
	Nonce    string
	Identity string
}

func captureIntentDigest(intent implementationCaptureIntent) [32]byte {
	raw, _ := json.Marshal(intent)
	return sha256.Sum256(raw)
}

func captureIndexLockBytes(intent implementationCaptureIntent) []byte {
	raw, _ := json.Marshal(struct {
		Intent [32]byte
		Nonce  string
	}{captureIntentDigest(intent), intent.Nonce})
	return append(raw, '\n')
}

func captureIndexLockPath(ctx context.Context, r WorktreeReceipt) (string, error) {
	path, err := worktreeCommand(ctx, r.Path, "rev-parse", "--path-format=absolute", "--git-path", "index.lock")
	if err != nil || filepath.Clean(path) != filepath.Join(r.GitDir, "index.lock") {
		return "", errors.Join(ErrConflict, err)
	}
	return filepath.Clean(path), nil
}

// Only this producer creates a managed index.lock. Existing Git-created locks
// have no such proof and cannot be adopted by observing their path or age.
func acquireCaptureIndexLock(ctx context.Context, intent implementationCaptureIntent, slot string, lease WorktreeLeasePort) (*os.File, error) {
	if err := validateCaptureAuthority(ctx, intent, slot, lease); err != nil {
		return nil, err
	}
	path, err := captureIndexLockPath(ctx, intent.Command.Worktree)
	if err != nil {
		return nil, err
	}
	if err = lease.Validate(ctx, intent.Command.Worktree.Origin, path); err != nil {
		return nil, fmt.Errorf("capture index.lock authority %q: %w", path, err)
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	proofPath := filepath.Join(slot, "index-lock.json")
	if _, err = os.Lstat(proofPath); err == nil {
		return reopenCaptureIndexLock(ctx, intent, slot, path, lease)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	f, err := openOwnedGitIndexLock(path, true)
	if err != nil {
		return nil, errors.Join(ErrGitOwnerUnknown, err)
	}
	identity, err := gitIndexLockIdentity(f)
	if err == nil {
		_, err = f.Write(captureIndexLockBytes(intent))
	}
	if err == nil {
		err = f.Sync()
	}
	if err == nil {
		err = writeCandidateRecord(proofPath, implementationIndexLock{Intent: captureIntentDigest(intent), Nonce: intent.Nonce, Identity: identity})
	}
	if err != nil {
		_ = f.Close() // Keep the unproven file; failed proof creation is not cleanup authority.
		return nil, err
	}
	return f, nil
}

func reopenCaptureIndexLock(ctx context.Context, intent implementationCaptureIntent, slot, path string, lease WorktreeLeasePort) (*os.File, error) {
	if err := captureGitProcessesSettled(intent, slot); err != nil {
		return nil, err
	}
	f, err := openOwnedGitIndexLock(path, false)
	if err != nil {
		return nil, errors.Join(ErrGitOwnerUnknown, err)
	}
	if err = validateCaptureLockFile(intent, slot, f); err == nil {
		err = validateCaptureAuthority(ctx, intent, slot, lease)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func validateCaptureLockFile(intent implementationCaptureIntent, slot string, f *os.File) error {
	var proof implementationIndexLock
	raw, err := os.ReadFile(filepath.Join(slot, "index-lock.json"))
	if err != nil || json.Unmarshal(raw, &proof) != nil || proof.Intent != captureIntentDigest(intent) || proof.Nonce != intent.Nonce || proof.Identity == "" {
		return errors.Join(ErrConflict, err)
	}
	identity, err := gitIndexLockIdentity(f)
	if err != nil || identity != proof.Identity {
		return errors.Join(ErrConflict, err)
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(f, 8192))
	if err != nil || !bytes.Equal(data, captureIndexLockBytes(intent)) {
		return errors.Join(ErrConflict, err)
	}
	return nil
}

func releaseCaptureIndexLock(ctx context.Context, intent implementationCaptureIntent, slot string, f *os.File, lease WorktreeLeasePort) error {
	if err := captureGitProcessesSettled(intent, slot); err != nil {
		return err
	}
	if err := validateCaptureLockFile(intent, slot, f); err != nil {
		return err
	}
	if err := validateCaptureAuthority(ctx, intent, slot, lease); err != nil {
		return err
	}
	if err := lease.Validate(ctx, intent.Command.Worktree.Origin, f.Name()); err != nil {
		return fmt.Errorf("capture index.lock deletion authority %q: %w", f.Name(), err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := removeOwnedGitIndexLock(f); err != nil {
		return err
	}
	return sealCaptureLockRemoval(intent, slot)
}

func sealCaptureLockRemoval(intent implementationCaptureIntent, slot string) error {
	var proof implementationIndexLock
	raw, err := os.ReadFile(filepath.Join(slot, "index-lock.json"))
	if err != nil || json.Unmarshal(raw, &proof) != nil || proof.Intent != captureIntentDigest(intent) || proof.Nonce != intent.Nonce || proof.Identity == "" {
		return errors.Join(ErrConflict, err)
	}
	return writeCandidateRecord(filepath.Join(slot, "index-lock-removed.json"), proof)
}

func captureLockRemovalSealed(intent implementationCaptureIntent, slot string) (bool, error) {
	raw, err := os.ReadFile(filepath.Join(slot, "index-lock-removed.json"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	var removed, original implementationIndexLock
	if err != nil || json.Unmarshal(raw, &removed) != nil {
		return false, errors.Join(ErrConflict, err)
	}
	raw, err = os.ReadFile(filepath.Join(slot, "index-lock.json"))
	if err != nil || json.Unmarshal(raw, &original) != nil || original != removed || removed.Intent != captureIntentDigest(intent) || removed.Nonce != intent.Nonce || removed.Identity == "" {
		return false, errors.Join(ErrConflict, err)
	}
	return true, nil
}

func validateCaptureAuthority(ctx context.Context, intent implementationCaptureIntent, slot string, lease WorktreeLeasePort) error {
	r := intent.Command.Worktree
	if err := validateGitOwnerStep(ctx, gitOwnerStep{Worktree: r, Slot: slot, Name: "capture"}, lease); err != nil {
		return err
	}
	identity, err := identifyGitAllocation(r, slot)
	if err != nil || identity != intent.Allocation {
		return errors.Join(ErrConflict, err)
	}
	return validateOwnedWorktree(ctx, r)
}

func captureGitProcessesSettled(intent implementationCaptureIntent, slot string) error {
	completed := false
	for _, name := range []string{"receipt.json", "index-lock-removed.json"} {
		if _, err := os.Lstat(filepath.Join(slot, name)); err == nil {
			completed = true
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for _, name := range []string{"capture-tag", "capture-pin"} {
		e, found, err := readGitOwnerStep(slot, name)
		if err != nil {
			return err
		}
		if completed && !found {
			return ErrGitOwnerUnknown
		}
		if found && (e.Step.Worktree != intent.Command.Worktree || !gitOwnerProcessSettled(e.Process)) {
			return ErrGitOwnerUnknown
		}
	}
	return nil
}
