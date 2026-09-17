package studio

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
)

// ConflictFixCommand is supplied only after Flow ReadConflictRepair. The lease
// authenticates the current repair claim, including when the receipt belongs to
// the original Implementer. Receipt ownership alone is never execution authority.
type ConflictFixCommand struct {
	Fix            FixCommand
	Workspace      WorktreeReceipt
	Lease          WorktreeLeasePort
	SourceAgentRun AgentRunID
	Finalization   ImplementationFinalization
}

// conflictFixAssignment projects the sealed Node command, never the Conductor
// proposal input. Flow owns command/source/revision authorization.
func conflictFixAssignment(r NodeRunRequest) (FixAssignmentMaterial, [32]byte, error) {
	var node struct{ ConflictRepair *conflictFixMaterial }
	var a FixAssignmentMaterial
	if r.Material == nil || validateTaskMaterial(&r) != nil || json.Unmarshal(r.Material.Node, &node) != nil || node.ConflictRepair == nil {
		return a, [32]byte{}, ErrConflict
	}
	m := node.ConflictRepair
	c := m.Command
	if c.Assignment == nil {
		return a, [32]byte{}, ErrConflict
	}
	a = *c.Assignment
	if !validConflictFixCommand(r, m) || !validConflictFixLineage(r, m) {
		return a, [32]byte{}, ErrConflict
	}
	var expected, actual any
	if json.Unmarshal(m.Implementation, &expected) != nil || json.Unmarshal(r.Material.Inputs["implementation"].Binding, &actual) != nil || !reflect.DeepEqual(expected, actual) {
		return a, [32]byte{}, ErrConflict
	}
	return a, c.Digest, nil
}

type conflictFixMaterial struct {
	Command struct {
		Project, Goal, Task, Action, AnalysisRun string
		Digest, ProposalDigest                   [32]byte
		Assignment                               *FixAssignmentMaterial
	}
	Implementation       json.RawMessage
	ImplementationDigest [32]byte
}

func validConflictFixCommand(r NodeRunRequest, m *conflictFixMaterial) bool {
	c, a := m.Command, m.Command.Assignment
	return c.Project == r.Project && c.Goal == r.Goal && c.Task == r.Task && c.Action == a.Mode && (a.Mode == "original_implementer_resume" || a.Mode == "isolated_fixer") && c.AnalysisRun == a.Lineage.SourceRun && c.Digest != ([32]byte{}) && c.ProposalDigest == r.Material.Inputs["assignment"].Digest
}

func validConflictFixLineage(r NodeRunRequest, m *conflictFixMaterial) bool {
	l := m.Command.Assignment.Lineage
	return l.Project == r.Project && l.Goal == r.Goal && l.Task == r.Task && validKey(l.PreviousRun) && validKey(l.PreviousNodeRun) && validKey(l.FinalizationNodeRun) && validKey(l.SourceRun) && l.ImplementationDigest != ([32]byte{}) && l.ImplementationDigest == m.ImplementationDigest && l.ImplementationDigest == r.Material.Inputs["implementation"].Digest
}

// AdmitConflictFix retains the M6 predecessor/authority/usage fences and creates
// a new manifest. It neither edits source nor treats Maestro authorization as review.
func (s *Store) AdmitConflictFix(ctx context.Context, c ConflictFixCommand) (RunManifest, error) {
	a, digest, err := conflictFixAssignment(c.Fix.Request)
	if err != nil {
		return RunManifest{}, err
	}
	if err = validateConflictWorkspace(ctx, c, a); err != nil {
		return RunManifest{}, err
	}
	if _, err = conflictImplementation(ctx, c, a); err != nil {
		return RunManifest{}, err
	}
	previous, err := s.Manifest(ctx, c.Fix.PreviousLane, AgentRunID(a.Lineage.PreviousRun))
	if err != nil {
		return RunManifest{}, err
	}
	if a.Mode == "isolated_fixer" && previous.Admission.Execution.Workspace == c.Workspace.Path {
		return RunManifest{}, ErrConflict
	}
	return s.admitAssignedFix(ctx, c.Fix, a, digest, "resolve integration conflict; submit a new implementation for independent gate and review")
}

func validateConflictWorkspace(ctx context.Context, c ConflictFixCommand, a FixAssignmentMaterial) error {
	q, w := c.Fix.Request, c.Workspace
	if c.Lease.Validate == nil || c.Fix.Execution.Workspace != w.Path {
		return ErrConflict
	}
	if err := c.Lease.Validate(ctx, w.Origin, w.Path); err != nil {
		return err
	}
	expected, slot, err := planWorktree(ctx, WorktreeCommand{Origin: w.Origin, GitRepository: w.GitRepository, Root: filepath.Dir(filepath.Dir(w.Path)), BaseCommit: w.BaseCommit})
	if err != nil {
		return err
	}
	owned, err := reopenWorktree(ctx, slot, expected)
	if err != nil {
		return err
	}
	if owned != w || w.Origin.Project != q.Project || w.Origin.Goal != q.Goal || w.Origin.Task != q.Task {
		return ErrConflict
	}
	return conflictWorkspaceOrigin(q, w.Origin, a)
}

func conflictWorkspaceOrigin(q NodeRunRequest, origin WorktreeOrigin, a FixAssignmentMaterial) error {
	if a.Mode == "original_implementer_resume" {
		// The retained implementation and predecessor manifest bind this receipt;
		// its original allocation Run can predate multiple repairs.
		return nil
	}
	if origin.Node != q.Node {
		return ErrConflict
	}
	// resumeFix authenticates the exact predecessor manifest/workspace, including
	// a checkout allocated before multiple parks. Replacement has its own chain.
	if q.ContinuationRun != "" || slices.Contains(q.ReplacedRuns, origin.RunID) {
		return nil
	}
	if origin.RunID != q.RunID || origin.Epoch != q.Epoch || origin.ClaimToken != q.ClaimToken {
		return ErrConflict
	}
	return nil
}

// The retained input must be the predecessor's actual implementation, not merely
// an unrelated payload with a matching transport digest.
func conflictImplementation(ctx context.Context, c ConflictFixCommand, a FixAssignmentMaterial) (ImplementationArtifact, error) {
	var ref ImplementationReference
	if json.Unmarshal(c.Fix.Request.Material.Inputs["implementation"].Payload, &ref) != nil {
		return ImplementationArtifact{}, ErrConflict
	}
	previous, err := ReadImplementation(ctx, c.Workspace.GitRepository, ref)
	if err != nil {
		return previous, err
	}
	p, q := previous.Provenance, c.Fix.Request
	if p.Project != q.Project || p.Goal != q.Goal || p.Task != q.Task || p.RunID != a.Lineage.PreviousNodeRun {
		return previous, ErrConflict
	}
	if a.Mode == "original_implementer_resume" && p.WorktreeOwner != c.Workspace.Owner {
		return previous, ErrConflict
	}
	return previous, nil
}

// CaptureConflictImplementation preserves the old ownership receipt but binds the
// new immutable Artifact to the active repair Run, not the terminal Implementer.
// The caller holds the current exclusive lease and quiesces the repair executor.
func CaptureConflictImplementation(ctx context.Context, c ConflictFixCommand, commit string) (ImplementationReference, error) {
	return captureConflictImplementation(ctx, c, ImplementationCommand{Worktree: c.Workspace, Commit: commit, SourceAgentRun: c.SourceAgentRun, Finalization: c.Finalization})
}

func captureConflictImplementation(ctx context.Context, c ConflictFixCommand, command ImplementationCommand) (ImplementationReference, error) {
	a, _, err := conflictFixAssignment(c.Fix.Request)
	if err != nil {
		return ImplementationReference{}, err
	}
	if err = validateConflictWorkspace(ctx, c, a); err != nil {
		return ImplementationReference{}, err
	}
	previous, err := conflictImplementation(ctx, c, a)
	if err != nil {
		return ImplementationReference{}, err
	}
	if command.Worktree != c.Workspace {
		return ImplementationReference{}, ErrConflict
	}
	if _, err = worktreeCommand(ctx, c.Workspace.GitRepository, "merge-base", "--is-ancestor", previous.Commit, command.Commit); err != nil {
		return ImplementationReference{}, err
	}
	ref, err := CaptureImplementation(ctx, command, c.Lease)
	if err != nil {
		return ImplementationReference{}, err
	}
	artifact, err := ReadImplementation(ctx, c.Workspace.GitRepository, ref)
	if err != nil {
		return ImplementationReference{}, err
	}
	q := c.Fix.Request
	artifact.Provenance = ImplementationProvenance{Project: q.Project, Goal: q.Goal, Task: q.Task, Node: q.Node, RunID: q.RunID, Epoch: q.Epoch, WorktreeOwner: c.Workspace.Owner, SourceAgentRun: command.SourceAgentRun, FinalizationNode: command.Finalization.Node, FinalizationRunID: command.Finalization.RunID, FinalizationEpoch: command.Finalization.Epoch}
	return retainImplementation(ctx, c.Workspace.GitRepository, artifact)
}
