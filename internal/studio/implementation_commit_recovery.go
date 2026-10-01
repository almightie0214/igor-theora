package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type ImplementationCommitObservation struct {
	Commit         string
	Digest         [32]byte
	EffectsSettled bool
	Remaining      string
}

// ObserveImplementationCommit never prepares an intent or stages files. Exact
// parent/tree/subject/checkout evidence is separate from native child settlement.
func ObserveImplementationCommit(ctx context.Context, r WorktreeReceipt, submission ImplementationSubmission) (ImplementationCommitObservation, error) {
	var out ImplementationCommitObservation
	slot := implementationCommitSlot(r, submission)
	intentFound, err := readImplementationCommitIntent(r, submission, slot)
	if err != nil || !intentFound {
		return out, err
	}
	out.Remaining = "commit"
	commit, found, err := readImplementationCommitReceipt(ctx, r, submission, slot)
	if err != nil {
		return out, err
	}
	if found {
		raw, err := os.ReadFile(filepath.Join(slot, "receipt.json"))
		if err != nil {
			return out, err
		}
		out.Digest = sha256.Sum256(raw)
	} else {
		commit, _, err = reconcileImplementationCommit(ctx, r, submission)
		if err != nil {
			return out, err
		}
	}
	out.Commit = commit
	complete, err := committedGitStepsSettled(r, slot)
	if err != nil {
		out.Remaining = "native_git_unknown"
		return out, nil
	}
	out.EffectsSettled = commit != "" && complete
	if out.EffectsSettled {
		out.Remaining = "commit_receipt"
		if found {
			out.Remaining = ""
		}
	}
	return out, nil
}

func readImplementationCommitIntent(r WorktreeReceipt, submission ImplementationSubmission, slot string) (bool, error) {
	raw, err := os.ReadFile(filepath.Join(slot, "intent.json"))
	if errors.Is(err, os.ErrNotExist) {
		if _, slotErr := os.Lstat(slot); !errors.Is(slotErr, os.ErrNotExist) {
			return false, errors.Join(ErrGitOwnerUnknown, slotErr)
		}
		return false, nil
	}
	var intent implementationCommitIntent
	if err != nil || json.Unmarshal(raw, &intent) != nil || intent.Worktree != r || intent.Submission != submission {
		return false, errors.Join(ErrConflict, err)
	}
	identity, err := identifyGitAllocation(r, slot)
	if err != nil || identity != intent.Allocation {
		return false, errors.Join(ErrConflict, err)
	}
	return true, nil
}

func committedGitStepsSettled(r WorktreeReceipt, slot string) (bool, error) {
	complete := true
	for _, name := range []string{"implementation-stage", "implementation-tree", "implementation-commit"} {
		e, found, err := readGitOwnerStep(slot, name)
		if err != nil {
			return false, err
		}
		if !found {
			complete = false
			continue
		}
		if e.Step.Worktree != r || !gitOwnerProcessSettled(e.Process) {
			return false, ErrGitOwnerUnknown
		}
		if _, err = gitOwnerProcessResult(e.Step, e.Process); err != nil {
			complete = false
		}
	}
	return complete, nil
}

// A replayed add receipt cannot hide bytes changed after staging. These reads
// do not refresh the index and precede the current-authority commit dispatch.
func validateStagedImplementation(ctx context.Context, r WorktreeReceipt, excluded ExcludedInventory) error {
	if _, err := worktreeCommand(ctx, r.Path, "-c", "core.fsmonitor=false", "diff", "--quiet", "--no-ext-diff", "--"); err != nil {
		return errors.Join(ErrConflict, err)
	}
	out, err := submissionGit(ctx, r.Path, "", nil, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil || out != "" {
		return errors.Join(ErrConflict, err)
	}
	observed, err := observeExcludedInventory(ctx, r.Path)
	if err != nil || observed != excluded {
		return errors.Join(ErrConflict, err)
	}
	return nil
}
