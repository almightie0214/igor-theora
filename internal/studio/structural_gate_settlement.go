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

// GateNotStartedError is issued only before this executor reserves its slot.
// A pre-existing slot is deliberately not classified as a fresh failed admission.
type GateNotStartedError struct{ Err error }

func (e *GateNotStartedError) Error() string { return e.Err.Error() }
func (e *GateNotStartedError) Unwrap() error { return e.Err }

// StructuralGateEffectsSettled concerns process lifetime, not checker validity.
// Cancellation and incomplete reports never constitute a gate pass.
func StructuralGateEffectsSettled(a StructuralGateArtifact) bool {
	return gateProcessSettled(a.Build) && gateProcessSettled(a.Check)
}

func gateProcessSettled(p processReceipt) bool {
	if !p.Activated && p.PID == 0 {
		return p.SignalError == "" && p.DescendantError == ""
	}
	return p.Exited && p.DescendantsCleared && p.DrainComplete && p.SignalError == "" && p.DescendantError == ""
}

// ReadSettledStructuralGate requires a sealed owner result; intent-only crashes
// cannot be converted to no-effect evidence by process absence or timeout.
func ReadSettledStructuralGate(ref StructuralGateReference) (StructuralGateArtifact, error) {
	a, err := ReadStructuralGate(ref)
	if err != nil {
		return a, err
	}
	if !StructuralGateEffectsSettled(a) {
		return a, errors.New("structural gate process effects remain unknown")
	}
	return a, nil
}

// ConfirmStructuralGateStopped reads only the configured original slot. It never
// recreates a missing receipt or infers completion from a missing OS process.
func ConfirmStructuralGateStopped(ctx context.Context, scratch, repository string, candidate CandidateReference) (StructuralGateReference, error) {
	slot := filepath.Join(scratch, "structural-gate")
	raw, err := os.ReadFile(filepath.Join(slot, "receipt.json"))
	if err != nil {
		return StructuralGateReference{}, err
	}
	ref := StructuralGateReference{Path: filepath.Join(slot, "receipt.json"), Digest: sha256.Sum256(raw)}
	a, err := ReadSettledStructuralGate(ref)
	if err != nil {
		return StructuralGateReference{}, err
	}
	raw, err = os.ReadFile(filepath.Join(slot, "intent.json"))
	if err != nil {
		return StructuralGateReference{}, err
	}
	var intent StructuralGateArtifact
	if json.Unmarshal(raw, &intent) != nil {
		return StructuralGateReference{}, ErrConflict
	}
	if err = validateGateStopBinding(a, intent, scratch, repository, candidate); err != nil {
		return StructuralGateReference{}, err
	}
	original, err := ReadCandidate(ctx, repository, candidate)
	if err != nil {
		return StructuralGateReference{}, err
	}
	if original.Commit != a.Commit || original.Tree != a.Tree || original.Head != a.Head || original.Preparation != candidateProvenance(a.Command.Workspace) {
		return StructuralGateReference{}, ErrConflict
	}
	return ref, nil
}

func validateGateStopBinding(a, intent StructuralGateArtifact, scratch, repository string, candidate CandidateReference) error {
	if !reflect.DeepEqual(intent.Command, a.Command) || intent.Candidate != a.Candidate || intent.Approval != a.Approval {
		return ErrConflict
	}
	if a.Command.Execution.Scratch != scratch || a.Command.Workspace.GitRepository != repository || a.Candidate != candidate || a.Command.Candidate != candidate {
		return ErrConflict
	}
	if a.Command.Execution.ScopeDigest != StructuralGateScopeDigest(a.Command) || a.Approval.Payload.ScopeDigest != a.Command.Execution.ScopeDigest {
		return ErrConflict
	}
	return nil
}
