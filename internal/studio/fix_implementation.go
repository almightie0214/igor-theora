package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
)

// CaptureFixImplementation authenticates the admitted Fix and predecessor before
// rebinding retained checkout ownership to the active Run. The receipt itself is
// never rewritten: original-lane fixes retain their original checkout/Lane.
func (s *Store) CaptureFixImplementation(ctx context.Context, m RunManifest, workspace WorktreeReceipt, commit string, lease WorktreeLeasePort) (ImplementationReference, error) {
	current, err := s.Manifest(ctx, m.Admission.Lane, m.ID)
	if err != nil {
		return ImplementationReference{}, err
	}
	if current.Digest != m.Digest || current.Admission.Fix == nil || current.Admission.Origin.NodeRun == nil {
		return ImplementationReference{}, ErrConflict
	}
	q := *current.Admission.Origin.NodeRun
	assignment, err := fixAssignment(q)
	if err != nil {
		return ImplementationReference{}, err
	}
	if err := s.validateFixCaptureWorkspace(ctx, current, assignment, workspace); err != nil {
		return ImplementationReference{}, err
	}
	if err := s.validateFixImplementationLineage(ctx, current, workspace, commit); err != nil {
		return ImplementationReference{}, err
	}
	ref, err := CaptureImplementation(ctx, ImplementationCommand{Worktree: workspace, Commit: commit}, lease)
	if err != nil {
		return ImplementationReference{}, err
	}
	artifact, err := ReadImplementation(ctx, workspace.GitRepository, ref)
	if err != nil {
		return ImplementationReference{}, err
	}
	artifact.Provenance = ImplementationProvenance{Project: q.Project, Goal: q.Goal, Task: q.Task, Node: q.Node, RunID: q.RunID, Epoch: q.Epoch, WorktreeOwner: workspace.Owner}
	artifact.Corrections, err = s.correctionEvidence(ctx, current, assignment)
	if err != nil {
		return ImplementationReference{}, err
	}
	return retainImplementation(ctx, workspace.GitRepository, artifact)
}

func (s *Store) validateFixImplementationLineage(ctx context.Context, m RunManifest, w WorktreeReceipt, commit string) error {
	q := *m.Admission.Origin.NodeRun
	a, err := fixAssignment(q)
	if err != nil {
		return err
	}
	var ref ImplementationReference
	if err = json.Unmarshal(q.Material.Inputs["implementation"].Payload, &ref); err != nil {
		return err
	}
	implementation, err := ReadImplementation(ctx, w.GitRepository, ref)
	if err != nil {
		return err
	}
	var prior RunManifest
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var e error
		prior, e = replacementManifest(ctx, tx, q.Project, a.Lineage.PreviousNodeRun)
		return e
	})
	if err != nil {
		return err
	}
	p := implementation.Provenance
	priorOrigin := prior.Admission.Origin.NodeRun
	if priorOrigin == nil {
		return ErrConflict
	}
	expected := ImplementationProvenance{Project: q.Project, Goal: q.Goal, Task: q.Task, Node: priorOrigin.Node, RunID: a.Lineage.PreviousNodeRun, Epoch: priorOrigin.Epoch, WorktreeOwner: p.WorktreeOwner}
	if string(prior.ID) != a.Lineage.PreviousRun || p != expected {
		return ErrConflict
	}
	var ownership WorktreeReceipt
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(prior.Admission.Execution.Workspace), "receipt.json"))
	if err != nil {
		return err
	}
	if json.Unmarshal(raw, &ownership) != nil || ownership.Path != prior.Admission.Execution.Workspace || ownership.Owner != p.WorktreeOwner {
		return ErrConflict
	}
	if err = ValidateWorktreeReceipt(ctx, ownership); err != nil {
		return err
	}
	_, err = worktreeCommand(ctx, w.Path, "merge-base", "--is-ancestor", implementation.Commit, commit)
	return err
}

func (s *Store) validateFixCaptureWorkspace(ctx context.Context, m RunManifest, assignment FixAssignmentMaterial, w WorktreeReceipt) error {
	q := m.Admission.Origin.NodeRun
	if w.Path != m.Admission.Execution.Workspace || w.Origin.Project != q.Project || w.Origin.Goal != q.Goal || w.Origin.Task != q.Task {
		return ErrConflict
	}
	if err := ValidateWorktreeReceipt(ctx, w); err != nil {
		return err
	}
	expected := WorktreeOrigin{Project: q.Project, Goal: q.Goal, Task: q.Task, Node: q.Node, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	if assignment.Mode == "isolated_fixer" && w.Origin == expected {
		return nil
	}
	var implementation AgentRunID
	if assignment.Mode == "original_implementer_resume" {
		implementation = AgentRunID(assignment.Lineage.PreviousRun)
	}
	resolved, err := s.ResolveFixWorkspace(ctx, *q, m.Admission.Lane, implementation, &w)
	if err != nil {
		return err
	}
	if resolved == nil {
		return ErrConflict
	}
	return nil
}
