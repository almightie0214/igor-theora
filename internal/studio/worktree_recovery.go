package studio

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// Only reconciliations are serialized here. Normal allocations keep their
// create-only guard; the trusted port must prove the original executor stopped
// and its exact workspace/shared-Git reservation is still held throughout.
var worktreeRecovery sync.Mutex

// ReadWorktreeIntent reads the original allocation, including its original base.
// It never derives that base from a target ref which may have moved meanwhile.
func ReadWorktreeIntent(ctx context.Context, repo, root string, origin WorktreeOrigin) (WorktreeReceipt, error) {
	common, err := gitPhysicalPath(ctx, repo, "--git-common-dir")
	if err != nil {
		return WorktreeReceipt{}, err
	}
	root, err = physicalDirectory(root)
	if err != nil {
		return WorktreeReceipt{}, err
	}
	slot := filepath.Join(root, worktreeOwner(common, origin))
	actual, err := physicalDirectory(slot)
	if err != nil || actual != slot {
		return WorktreeReceipt{}, ErrConflict
	}
	raw, err := os.ReadFile(filepath.Join(slot, "intent.json"))
	if err != nil {
		return WorktreeReceipt{}, err
	}
	var intent WorktreeReceipt
	if err = json.Unmarshal(raw, &intent); err != nil {
		return intent, err
	}
	expected, _, err := planWorktree(ctx, WorktreeCommand{Origin: origin, GitRepository: repo, Root: root, BaseCommit: intent.BaseCommit})
	if err != nil {
		return WorktreeReceipt{}, err
	}
	if intent != expected {
		return WorktreeReceipt{}, ErrConflict
	}
	return intent, nil
}

// RecoverWorktreeAllocation completes only an existing, authenticated intent.
// A branch-only failure reuses the exact branch. An owned registered checkout
// is retained byte-for-byte. Foreign/ambiguous registration and incomplete index
// stay fenced; this never resets, removes, prunes, moves or force-adds anything.
func RecoverWorktreeAllocation(ctx context.Context, intent WorktreeReceipt, port WorktreeLeasePort) (WorktreeReceipt, error) {
	worktreeRecovery.Lock()
	defer worktreeRecovery.Unlock()
	return recoverWorktreeAllocation(ctx, intent, port)
}

func recoverWorktreeAllocation(ctx context.Context, intent WorktreeReceipt, port WorktreeLeasePort) (WorktreeReceipt, error) {
	r, err := ReadWorktreeIntent(ctx, intent.GitRepository, filepath.Dir(filepath.Dir(intent.Path)), intent.Origin)
	if err != nil || r != intent {
		return WorktreeReceipt{}, errors.Join(ErrConflict, err)
	}
	if port.Validate == nil {
		return WorktreeReceipt{}, ErrConflict
	}
	if err = port.Validate(ctx, r.Origin, r.Path); err != nil {
		return WorktreeReceipt{}, err
	}
	slot := filepath.Dir(r.Path)
	if _, err = os.Lstat(filepath.Join(slot, "receipt.json")); err == nil {
		owned, err := reopenWorktree(ctx, slot, r)
		if err != nil {
			return owned, err
		}
		return owned, ValidateWorktreeAllocation(ctx, owned)
	} else if !errors.Is(err, os.ErrNotExist) {
		return WorktreeReceipt{}, err
	}
	if _, err = os.Lstat(r.Path); errors.Is(err, os.ErrNotExist) {
		if err = completeUnregisteredWorktree(ctx, r, port); err != nil {
			return WorktreeReceipt{}, err
		}
	} else if err != nil {
		return WorktreeReceipt{}, err
	}
	return sealWorktreeAllocation(ctx, r, port)
}

func sealWorktreeAllocation(ctx context.Context, r WorktreeReceipt, port WorktreeLeasePort) (WorktreeReceipt, error) {
	var err error
	r.GitDir, err = gitPhysicalPath(ctx, r.Path, "--absolute-git-dir")
	if err != nil {
		return WorktreeReceipt{}, err
	}
	if err = validateOwnedWorktree(ctx, r); err != nil {
		return WorktreeReceipt{}, err
	}
	if err = ValidateWorktreeAllocation(ctx, r); err != nil {
		return WorktreeReceipt{}, err
	}
	if err = port.Validate(ctx, r.Origin, r.Path); err != nil {
		return WorktreeReceipt{}, err
	}
	if err = writeWorktreeRecord(filepath.Join(filepath.Dir(r.Path), "receipt.json"), r); err != nil {
		return WorktreeReceipt{}, err
	}
	return r, nil
}

// ValidateWorktreeAllocation checks a previously authenticated allocation's
// checkout index without modifying staged, dirty or untracked files.
func ValidateWorktreeAllocation(ctx context.Context, r WorktreeReceipt) error {
	if _, err := os.Stat(filepath.Join(r.GitDir, "index")); err != nil {
		return err
	}
	_, err := worktreeCommand(ctx, r.Path, "ls-files", "--stage")
	return err
}

func completeUnregisteredWorktree(ctx context.Context, r WorktreeReceipt, port WorktreeLeasePort) error {
	path, err := worktreeAddPath(r)
	if err != nil {
		return err
	}
	if err = rejectSymbolicWorktreeBranch(ctx, r); err != nil {
		return err
	}
	registrations, err := worktreeCommand(ctx, r.GitRepository, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return err
	}
	for _, field := range strings.Split(registrations, "\x00") {
		if field == "branch "+r.WorktreeBranchRef || field == "worktree "+filepath.ToSlash(r.Path) {
			return ErrConflict
		}
	}
	refs, err := worktreeCommand(ctx, r.GitRepository, "for-each-ref", "--format=%(refname) %(objectname) %(symref)", r.WorktreeBranchRef)
	if err != nil {
		return err
	}
	args := []string{"worktree", "add", "--lock", "--reason", r.Owner}
	if refs == "" {
		args = append(args, "-b", strings.TrimPrefix(r.WorktreeBranchRef, "refs/heads/"), "--", path, r.BaseCommit)
	} else {
		if strings.TrimSpace(refs) != r.WorktreeBranchRef+" "+r.BaseCommit {
			return ErrConflict
		}
		args = append(args, "--", path, strings.TrimPrefix(r.WorktreeBranchRef, "refs/heads/"))
	}
	if err = port.Validate(ctx, r.Origin, r.Path); err != nil {
		return err
	}
	_, err = worktreeCommand(ctx, r.GitRepository, args...)
	return err
}

func rejectSymbolicWorktreeBranch(ctx context.Context, r WorktreeReceipt) error {
	_, err := worktreeCommand(ctx, r.GitRepository, "symbolic-ref", "-q", r.WorktreeBranchRef)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil
	}
	return errors.Join(ErrConflict, err)
}
