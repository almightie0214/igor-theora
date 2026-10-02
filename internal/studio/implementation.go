package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"path/filepath"
)

// ImplementationCommand captures an already committed, quiescent owned checkout.
// The trusted caller holds the exclusive Flow workspace lease throughout capture;
// neither an agent's completion message nor an ownership receipt grants that lease.
// Normal dirty files are rejected. Only the sealed ignored inventory may remain.
// Submodules and sparse/hidden index entries fail closed: their bytes cannot be
// promised by this repository's object retention alone.
type ImplementationCommand struct {
	ExcludedInventory ExcludedInventory
	Worktree          WorktreeReceipt
	Commit            string
	SourceAgentRun    AgentRunID
	Finalization      ImplementationFinalization
}

type ImplementationFinalization struct {
	WorkUnit, RunID string
	Epoch           int64
}

// ImplementationProvenance deliberately excludes the live claim token and private
// Lane material. The full ownership receipt stays in Studio's allocation directory.
type ImplementationProvenance struct {
	Project, Goal, Task, WorkUnit, RunID, WorktreeOwner string
	Epoch                                               int64
	SourceAgentRun                                      AgentRunID
	FinalizationWorkUnit, FinalizationRunID             string
	FinalizationEpoch                                   int64
}

type ImplementationArtifact struct {
	Commit, Tree, Base string
	Provenance         ImplementationProvenance
	Corrections        *CorrectionEvidence `json:",omitempty"`
}

// ImplementationReference is the small Flow Artifact payload, not a Flow Source.
// Object is an annotated tag containing canonical JSON and pointing to C. Ref
// pins that object and C's reachable tree/history, including Base, across GC.
// Retention is intentionally indefinite until a future explicit lifecycle owner
// can prove no result/review/replay references remain. No release API is exposed.
type ImplementationReference struct {
	Object string
	Digest [32]byte
}

// CaptureImplementation has no Flow database access and does not move HEAD or a
// published ref. Object writes precede a create-only retention ref; interruption
// can leave harmless unreferenced objects, never a successful dangling reference.
// Recovery uses the original capture intent and native Git receipts. Missing
// child completion remains unknown; completed retention is never dispatched again.
func CaptureImplementation(ctx context.Context, c ImplementationCommand, port WorktreeLeasePort) (ImplementationReference, error) {
	a, err := implementationCaptureArtifact(ctx, c, port)
	if err != nil {
		return ImplementationReference{}, err
	}
	return retainCapturedImplementation(ctx, c, a, port)
}

func implementationCaptureArtifact(ctx context.Context, c ImplementationCommand, port WorktreeLeasePort) (ImplementationArtifact, error) {
	if !exactGitOID(c.Commit) || port.Validate == nil || !validKey(string(c.SourceAgentRun)) || !validIdentityText(c.Finalization.WorkUnit) || !validKey(c.Finalization.RunID) || c.Finalization.Epoch <= 0 {
		return ImplementationArtifact{}, errors.New("exact implementation commit and Flow workspace lease required")
	}
	r := c.Worktree
	if err := port.Validate(ctx, r.Origin, r.Path); err != nil {
		return ImplementationArtifact{}, err
	}
	command := WorktreeCommand{Origin: r.Origin, GitRepository: r.GitRepository, Root: filepath.Dir(filepath.Dir(r.Path)), BaseCommit: r.BaseCommit}
	expected, slot, err := planWorktree(ctx, command)
	if err != nil {
		return ImplementationArtifact{}, err
	}
	owned, err := reopenWorktree(ctx, slot, expected)
	if err != nil {
		return ImplementationArtifact{}, err
	}
	if owned != r {
		return ImplementationArtifact{}, ErrConflict
	}
	if err = validateImplementationSourceCheckout(ctx, r, c.Commit, c.ExcludedInventory); err != nil {
		return ImplementationArtifact{}, err
	}
	tree, err := worktreeCommand(ctx, r.Path, "rev-parse", "--verify", c.Commit+"^{tree}")
	if err != nil {
		return ImplementationArtifact{}, err
	}
	o := r.Origin
	a := ImplementationArtifact{Commit: c.Commit, Tree: tree, Base: r.BaseCommit, Provenance: ImplementationProvenance{Project: o.Project, Goal: o.Goal, Task: o.Task, WorkUnit: o.WorkUnit, RunID: o.RunID, Epoch: o.Epoch, WorktreeOwner: r.Owner, SourceAgentRun: c.SourceAgentRun, FinalizationWorkUnit: c.Finalization.WorkUnit, FinalizationRunID: c.Finalization.RunID, FinalizationEpoch: c.Finalization.Epoch}}
	// Recheck after resolving metadata. Exclusive lease/quiescence, not polling,
	// is the concurrency guarantee against source writers during capture.
	if err = validateImplementationSourceCheckout(ctx, r, c.Commit, c.ExcludedInventory); err != nil {
		return ImplementationArtifact{}, err
	}
	return a, nil
}

// ReadImplementation reopens exact retained evidence without consulting mutable
// source files or in-memory state. The caller supplies the approved repository.
func ReadImplementation(ctx context.Context, repo string, ref ImplementationReference) (ImplementationArtifact, error) {
	var a ImplementationArtifact
	if !exactGitOID(ref.Object) {
		return a, errors.New("invalid implementation reference")
	}
	if err := rejectSymbolicImplementationPin(ctx, repo, ref); err != nil {
		return a, err
	}
	pin, err := worktreeCommand(ctx, repo, "rev-parse", "--verify", implementationRef(ref))
	if err != nil || pin != ref.Object {
		return a, errors.New("implementation retention ref missing or changed")
	}
	data, err := worktreeCommand(ctx, repo, "cat-file", "tag", ref.Object)
	if err != nil {
		return a, err
	}
	raw, err := implementationTagPayload(data)
	if err != nil {
		return a, err
	}
	if sha256.Sum256(raw) != ref.Digest || json.Unmarshal(raw, &a) != nil {
		return ImplementationArtifact{}, errors.New("implementation content digest mismatch")
	}
	if err = validateImplementationArtifact(ctx, repo, a, data); err != nil {
		return ImplementationArtifact{}, err
	}
	return a, nil
}
