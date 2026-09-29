package studio

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

// CandidateStrategy fixes the supported local ort policy. GitVersion in
// the artifact also binds the actual engine. Arbitrary strategy/config input is
// not accepted; repository paths and checkout filters remain operator-approved.
const CandidateStrategy = "ort-renames50-no-renormalize-tracked-attributes"

type CandidateCommand struct {
	Workspace            WorktreeCommand // BaseCommit is the expected exact target head H.
	IntegrationBranchRef string
	Strategy             string
	Implementation       ImplementationReference
	IntegrationGitTarget IntegrationGitTarget // Trusted operator pin, never model input.
}

type CandidateArtifact struct {
	IntegrationBranchRef string
	Head                 string
	Commit               string
	Tree                 string
	Kind                 string
	MergeBases           []string
	Strategy             string
	GitVersion           string
	Implementation       ImplementationReference
	Preparation          ImplementationProvenance
	IntegrationGitTarget IntegrationGitTarget
	SourceGitRepository  string
	SourceIdentity       string
}

type CandidateReference struct {
	Object string
	Digest [32]byte
}

// PrepareCandidate is a local executor, not a Flow scheduler or publisher. The
// trusted caller holds Flow's target preparation reservation, source object-store
// effect lease and exclusive lease for the new Prepare Run workspace throughout this call. An incomplete attempt
// is quarantined, never automatically reset/replayed. Only complete receipts may
// reopen; no implementation checkout, target ref or Flow table is modified.
func PrepareCandidate(ctx context.Context, c CandidateCommand, port WorktreeLeasePort) (CandidateReference, error) {
	implementation, err := validateCandidateCommand(ctx, c)
	if err != nil {
		return CandidateReference{}, err
	}
	if err = prepareIntegrationHead(ctx, c, implementation, port); err != nil {
		return CandidateReference{}, err
	}
	expected, _, err := planWorktree(ctx, c.Workspace)
	if err != nil {
		return CandidateReference{}, err
	}
	// Ref storage may be case-insensitive even though Git refnames are not.
	// Conservatively reject case aliases on every filesystem before allocation.
	if strings.EqualFold(c.IntegrationBranchRef, expected.WorktreeBranchRef) {
		return CandidateReference{}, errors.New("candidate workspace branch cannot be the published target")
	}
	r, err := AllocateWorktree(ctx, c.Workspace, port)
	if err != nil {
		return CandidateReference{}, err
	}
	slot := filepath.Join(filepath.Dir(r.Path), "candidate")
	if err = os.Mkdir(slot, 0700); errors.Is(err, os.ErrExist) {
		return reopenCandidate(ctx, c, r, slot)
	}
	if err != nil {
		return CandidateReference{}, err
	}
	if err = persistCandidatePreparationIntent(c, r, slot); err != nil {
		return CandidateReference{}, err
	}
	if err = validateImplementationCheckout(ctx, r, c.Workspace.BaseCommit); err != nil {
		return CandidateReference{}, recordPreparationFailure(ctx, c, r, CandidateArtifact{}, implementation, err, slot, port)
	}
	a, err := mergeCandidate(ctx, c, r, implementation, slot, port)
	if err != nil {
		return CandidateReference{}, recordPreparationFailure(ctx, c, r, a, implementation, err, slot, port)
	}
	if err = validatePreparedCandidateTarget(ctx, c, a); err != nil {
		return CandidateReference{}, recordPreparationFailure(ctx, c, r, a, implementation, err, slot, port)
	}
	if err = writeCandidateRecord(filepath.Join(slot, "artifact.json"), a); err != nil {
		return CandidateReference{}, err
	}
	ref, err := retainPreparedCandidate(ctx, r, a, slot, port)
	if err != nil {
		return CandidateReference{}, err
	}
	if err = validateGitOwnerStep(ctx, gitOwnerStep{Worktree: r, Slot: slot, Name: "prepare"}, port); err != nil {
		return CandidateReference{}, err
	}
	return ref, writeCandidateRecord(filepath.Join(slot, "receipt.json"), ref)
}

func persistCandidatePreparationIntent(c CandidateCommand, r WorktreeReceipt, slot string) error {
	if err := writeCandidateRecord(filepath.Join(slot, "intent.json"), c); err != nil {
		return err
	}
	identity, err := identifyGitAllocation(r, slot)
	if err != nil {
		return err
	}
	return writeCandidateRecord(filepath.Join(slot, "allocation.json"), identity)
}

func validateCandidateCommand(ctx context.Context, c CandidateCommand) (ImplementationArtifact, error) {
	var zero ImplementationArtifact
	if c.Strategy != CandidateStrategy || !strings.HasPrefix(c.IntegrationBranchRef, "refs/heads/") || !exactGitOID(c.Workspace.BaseCommit) {
		return zero, errors.New("exact head, full target branch and supported merge strategy required")
	}
	repo := c.Workspace.GitRepository
	if _, err := worktreeCommand(ctx, repo, "check-ref-format", c.IntegrationBranchRef); err != nil {
		return zero, err
	}
	if err := validateCandidateTarget(ctx, c); err != nil {
		return zero, err
	}
	if _, err := validateIntegrationSource(ctx, repo, c.IntegrationGitTarget); err != nil {
		return zero, err
	}
	a, err := ReadImplementation(ctx, repo, c.Implementation)
	if err != nil {
		return zero, err
	}
	p, o := a.Provenance, c.Workspace.Origin
	if p.Project != o.Project || p.Goal != o.Goal || p.Task != o.Task || p.RunID == o.RunID {
		return zero, errors.New("candidate requires same task and separate Prepare Run")
	}
	return a, nil
}

func reopenCandidate(ctx context.Context, c CandidateCommand, r WorktreeReceipt, slot string) (CandidateReference, error) {
	var intent CandidateCommand
	var ref CandidateReference
	physical, err := physicalDirectory(slot)
	if err != nil || physical != slot {
		return ref, errors.New("candidate allocation directory replaced")
	}
	data, err := os.ReadFile(filepath.Join(slot, "intent.json"))
	if err != nil || json.Unmarshal(data, &intent) != nil || !reflect.DeepEqual(intent, c) {
		return ref, errors.New("candidate intent mismatch; reconciliation required")
	}
	if _, failureErr := os.Lstat(filepath.Join(slot, "failure.json")); !errors.Is(failureErr, os.ErrNotExist) {
		return ref, errors.New("candidate failure quarantined; reconciliation required")
	}
	data, err = os.ReadFile(filepath.Join(slot, "receipt.json"))
	if err != nil || json.Unmarshal(data, &ref) != nil {
		return CandidateReference{}, errors.New("candidate incomplete; reconciliation required")
	}
	a, err := ReadCandidate(ctx, r.GitRepository, ref)
	if err != nil {
		return CandidateReference{}, err
	}
	if err = validateCandidateReplay(a, c, r); err != nil {
		return CandidateReference{}, err
	}
	if err = validateImplementationCheckout(ctx, r, a.Commit); err != nil {
		return CandidateReference{}, err
	}
	if err = validatePreparedCandidateTarget(ctx, c, a); err != nil {
		return CandidateReference{}, err
	}
	return ref, nil
}

func validateCandidateReplay(a CandidateArtifact, c CandidateCommand, r WorktreeReceipt) error {
	if a.IntegrationGitTarget != c.IntegrationGitTarget || a.SourceGitRepository != c.Workspace.GitRepository || a.Head != c.Workspace.BaseCommit || a.IntegrationBranchRef != c.IntegrationBranchRef || a.Implementation != c.Implementation || a.Strategy != c.Strategy || a.Preparation != candidateProvenance(r) {
		return ErrConflict
	}
	return nil
}

func candidateProvenance(r WorktreeReceipt) ImplementationProvenance {
	o := r.Origin
	return ImplementationProvenance{Project: o.Project, Goal: o.Goal, Task: o.Task, WorkUnit: o.WorkUnit, RunID: o.RunID, Epoch: o.Epoch, WorktreeOwner: r.Owner}
}

func writeCandidateRecord(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	return errors.Join(err, f.Sync(), f.Close())
}
