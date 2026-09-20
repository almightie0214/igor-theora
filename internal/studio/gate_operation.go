package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// GateOperationCommand selects the original task scratch and exact candidate.
// Project and GoExecutable add trusted configuration checks when supplied.
type GateOperationCommand struct {
	Project, Repository, Scratch, GoExecutable string
	Candidate                                  CandidateReference
}

// Receipt is sealed owner evidence, even when process effects remain unknown.
// EffectsSettled is independent of Outcome: cancellation is never a gate pass.
// Missing Receipt cannot prove that a child never started or has now stopped.
type GateOperationObservation struct {
	Digest         [32]byte
	Intent         *StructuralGateArtifact
	Receipt        *StructuralGateArtifact
	Reference      StructuralGateReference
	EffectsSettled bool
	Cancelled      bool
}

// ObserveGateOperation reads retained results before any fresh execution claim.
// It never consults current Crew/process approval, starts a process, or writes
// evidence. New execution still requires StructuralGateAuthority in full.
func ObserveGateOperation(ctx context.Context, c GateOperationCommand) (GateOperationObservation, error) {
	var out GateOperationObservation
	slot, err := gateOperationSlot(ctx, c)
	if err != nil {
		return out, err
	}
	intent, intentRaw, err := readGateOperationRecord(filepath.Join(slot, "intent.json"))
	if errors.Is(err, os.ErrNotExist) {
		if _, receiptErr := os.Lstat(filepath.Join(slot, "receipt.json")); !errors.Is(receiptErr, os.ErrNotExist) {
			return out, ErrConflict
		}
		out.Digest = gateOperationDigest(c, nil, nil)
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if err = validateGateOperationSource(ctx, c, intent); err != nil {
		return out, err
	}
	out.Intent = &intent
	out.Digest = gateOperationDigest(c, intentRaw, nil)
	path := filepath.Join(slot, "receipt.json")
	a, raw, err := readGateOperationRecord(path)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if err = validateGateStopBinding(a, intent, c.Scratch, c.Repository, c.Candidate); err != nil {
		return out, err
	}
	if a.Head != intent.Head || a.Commit != intent.Commit || a.Tree != intent.Tree {
		return out, ErrConflict
	}
	out.Receipt, out.EffectsSettled = &a, StructuralGateEffectsSettled(a)
	out.Cancelled = a.Cancelled
	out.Reference = StructuralGateReference{Path: path, Digest: sha256.Sum256(raw)}
	out.Digest = gateOperationDigest(c, intentRaw, raw)
	return out, nil
}

func gateOperationSlot(ctx context.Context, c GateOperationCommand) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if c.Candidate.Object == "" || c.Candidate.Digest == [32]byte{} {
		return "", ErrConflict
	}
	physical, err := physicalDirectory(c.Scratch)
	if err != nil || physical != c.Scratch {
		return "", errors.Join(ErrConflict, err)
	}
	slot := filepath.Join(c.Scratch, "structural-gate")
	if _, err = os.Lstat(slot); errors.Is(err, os.ErrNotExist) {
		return slot, nil
	}
	if err != nil {
		return "", err
	}
	physical, err = physicalDirectory(slot)
	if err != nil || physical != slot {
		return "", errors.Join(ErrConflict, err)
	}
	return slot, nil
}

func readGateOperationRecord(path string) (StructuralGateArtifact, []byte, error) {
	var a StructuralGateArtifact
	info, err := os.Lstat(path)
	if err != nil {
		return a, nil, err
	}
	if !info.Mode().IsRegular() {
		return a, nil, ErrConflict
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return a, nil, err
	}
	a, err = ReadStructuralGate(StructuralGateReference{Path: path, Digest: sha256.Sum256(raw)})
	return a, raw, err
}

func validateGateOperationSource(ctx context.Context, c GateOperationCommand, a StructuralGateArtifact) error {
	if err := validateGateStopBinding(a, a, c.Scratch, c.Repository, c.Candidate); err != nil {
		return err
	}
	project := a.Command.Workspace.Origin.Project
	if project != a.Approval.Payload.Project || c.Project != "" && project != c.Project || c.GoExecutable != "" && a.Command.GoExecutable != c.GoExecutable {
		return ErrConflict
	}
	original, err := ReadCandidate(ctx, c.Repository, c.Candidate)
	if err != nil {
		return err
	}
	if original.Commit != a.Commit || original.Tree != a.Tree || original.Head != a.Head || original.Preparation != candidateProvenance(a.Command.Workspace) {
		return ErrConflict
	}
	return nil
}

func gateOperationDigest(c GateOperationCommand, intent, receipt []byte) [32]byte {
	raw, _ := json.Marshal(struct {
		Command         GateOperationCommand
		Intent, Receipt []byte
	}{c, intent, receipt})
	return sha256.Sum256(raw)
}
