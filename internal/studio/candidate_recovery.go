package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
)

type CandidatePreparationObservation struct {
	Reference      CandidateReference
	Failure        *PreparationFailure
	Digest         [32]byte
	EffectsSettled bool
	Remaining      string
}

// ReadCandidatePreparationCommand resolves only the original Run's stable
// allocation slot. It never derives a replacement H from the target's current
// head. An absent intent is unproven, not permission to create another attempt.
func ReadCandidatePreparationCommand(ctx context.Context, origin WorktreeOrigin, repository, root string) (CandidateCommand, bool, error) {
	var c CandidateCommand
	common, err := gitPhysicalPath(ctx, repository, "--git-common-dir")
	if err != nil {
		return c, false, err
	}
	physicalRoot, err := physicalDirectory(root)
	if err != nil || physicalRoot != root {
		return c, false, errors.Join(ErrConflict, err)
	}
	slot := filepath.Join(root, worktreeOwner(common, origin), "candidate")
	raw, err := os.ReadFile(filepath.Join(slot, "intent.json"))
	if errors.Is(err, os.ErrNotExist) {
		return c, false, nil
	}
	if err != nil || json.Unmarshal(raw, &c) != nil || c.Workspace.Origin != origin || c.Workspace.GitRepository != repository || c.Workspace.Root != root {
		return CandidateCommand{}, false, errors.Join(ErrConflict, err)
	}
	if physical, e := physicalDirectory(slot); e != nil || physical != slot {
		return CandidateCommand{}, false, errors.Join(ErrConflict, e)
	}
	return c, true, nil
}

// ObserveCandidatePreparation verifies sealed success/failure independently of
// mutable checkout/target state. Neither the failed receipt nor completed Git
// process evidence grants candidate, Gate or publication success.
func ObserveCandidatePreparation(ctx context.Context, c CandidateCommand) (CandidatePreparationObservation, error) {
	out := CandidatePreparationObservation{Remaining: "prepare"}
	r, slot, err := readPreparationOwner(ctx, c)
	if err != nil {
		return out, err
	}
	raw, err := os.ReadFile(filepath.Join(slot, "failure.json"))
	if err == nil {
		var ref PreparationFailureReference
		if json.Unmarshal(raw, &ref) != nil {
			return out, ErrConflict
		}
		evidence, e := ReadPreparationFailure(ctx, c)
		if e != nil {
			return out, e
		}
		out.Failure, out.Digest = &PreparationFailure{Evidence: evidence, Reference: ref}, sha256.Sum256(raw)
		out.EffectsSettled = preparationReceiptSettled(r, slot, "prepare-failure-commit", "prepare-failure-tag", "prepare-failure-pin") == nil
		out.Remaining = "quarantined_failure"
		return out, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return out, err
	}
	raw, err = os.ReadFile(filepath.Join(slot, "receipt.json"))
	if errors.Is(err, os.ErrNotExist) {
		if e := preparationProcessesSettled(r, slot); e != nil {
			out.Remaining = "native_git_unknown"
		}
		return out, nil
	}
	if err != nil || json.Unmarshal(raw, &out.Reference) != nil {
		return out, errors.Join(ErrConflict, err)
	}
	a, err := ReadCandidate(ctx, r.GitRepository, out.Reference)
	if err != nil {
		return out, err
	}
	if err = validateCandidateReplay(a, c, r); err != nil {
		return out, err
	}
	out.Digest = sha256.Sum256(raw)
	out.EffectsSettled = preparationReceiptSettled(r, slot, "prepare-materialize", "prepare-tag", "prepare-pin") == nil
	if out.EffectsSettled {
		out.Remaining = ""
	} else {
		out.Remaining = "native_git_unknown"
	}
	return out, nil
}

func readPreparationOwner(ctx context.Context, c CandidateCommand) (WorktreeReceipt, string, error) {
	r, allocation, err := planWorktree(ctx, c.Workspace)
	if err != nil {
		return r, "", err
	}
	slot := filepath.Join(allocation, "candidate")
	command, found, err := ReadCandidatePreparationCommand(ctx, c.Workspace.Origin, c.Workspace.GitRepository, c.Workspace.Root)
	if err != nil || !found || !reflect.DeepEqual(command, c) {
		return r, slot, errors.Join(ErrConflict, err)
	}
	var receipt WorktreeReceipt
	raw, err := os.ReadFile(filepath.Join(allocation, "receipt.json"))
	if err != nil || json.Unmarshal(raw, &receipt) != nil {
		return r, slot, errors.Join(ErrConflict, err)
	}
	r.GitDir = receipt.GitDir
	if receipt != r || r.GitDir == "" {
		return r, slot, ErrConflict
	}
	var expected gitAllocationIdentity
	raw, err = os.ReadFile(filepath.Join(slot, "allocation.json"))
	if err != nil || json.Unmarshal(raw, &expected) != nil {
		return r, slot, errors.Join(ErrGitOwnerUnknown, err)
	}
	actual, err := identifyGitAllocation(r, slot)
	if err != nil || actual != expected {
		return r, slot, errors.Join(ErrConflict, err)
	}
	return r, slot, nil
}

// CompleteCandidatePreparation completes retention of an already materialized,
// exact M. It never allocates, reruns a merge, changes H or promotes a failure.
func CompleteCandidatePreparation(ctx context.Context, c CandidateCommand, lease WorktreeLeasePort) (CandidateReference, error) {
	observed, err := ObserveCandidatePreparation(ctx, c)
	if err != nil {
		return CandidateReference{}, err
	}
	if observed.Failure != nil {
		return CandidateReference{}, observed.Failure
	}
	if observed.EffectsSettled {
		return observed.Reference, nil
	}
	r, slot, err := readPreparationOwner(ctx, c)
	if err != nil {
		return CandidateReference{}, err
	}
	if err = preparationProcessesSettled(r, slot); err != nil {
		return CandidateReference{}, err
	}
	var artifact CandidateArtifact
	raw, err := os.ReadFile(filepath.Join(slot, "artifact.json"))
	if err != nil || json.Unmarshal(raw, &artifact) != nil {
		return CandidateReference{}, errors.Join(ErrGitOwnerUnknown, err)
	}
	if err = validateCandidateReplay(artifact, c, r); err != nil {
		return CandidateReference{}, err
	}
	if err = validateImplementationCheckout(ctx, r, artifact.Commit); err != nil {
		return CandidateReference{}, err
	}
	if err = validatePreparedCandidateTarget(ctx, c, artifact); err != nil {
		return CandidateReference{}, err
	}
	ref, err := retainPreparedCandidate(ctx, r, artifact, slot, lease)
	if err != nil {
		return CandidateReference{}, err
	}
	if err = validateGitOwnerStep(ctx, gitOwnerStep{Worktree: r, Slot: slot, Name: "prepare"}, lease); err != nil {
		return CandidateReference{}, err
	}
	return ref, writeCandidateRecord(filepath.Join(slot, "receipt.json"), ref)
}

func preparationProcessesSettled(r WorktreeReceipt, slot string) error {
	for _, name := range []string{"prepare-merge-tree", "prepare-commit", "prepare-materialize", "prepare-tag", "prepare-pin", "prepare-failure-tree", "prepare-failure-commit", "prepare-failure-tag", "prepare-failure-pin"} {
		e, found, err := readGitOwnerStep(slot, name)
		if err != nil {
			return err
		}
		if found && (e.Step.Worktree != r || !gitOwnerProcessSettled(e.Process)) {
			return ErrGitOwnerUnknown
		}
	}
	return nil
}

func preparationReceiptSettled(r WorktreeReceipt, slot string, required ...string) error {
	if err := preparationProcessesSettled(r, slot); err != nil {
		return err
	}
	for _, name := range required {
		e, found, err := readGitOwnerStep(slot, name)
		if err != nil || !found {
			return errors.Join(ErrGitOwnerUnknown, err)
		}
		if _, err = gitOwnerProcessResult(e.Step, e.Process); err != nil {
			return err
		}
	}
	if _, err := os.Lstat(filepath.Join(r.GitDir, "index.lock")); !errors.Is(err, os.ErrNotExist) {
		return errors.Join(ErrGitOwnerUnknown, err)
	}
	return nil
}
