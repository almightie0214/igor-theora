package studio

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

type implementationCaptureIntent struct {
	Command    ImplementationCommand
	Artifact   ImplementationArtifact
	Allocation gitAllocationIdentity
	Nonce      string
}

type ImplementationCaptureObservation struct {
	Reference      ImplementationReference
	Digest         [32]byte
	EffectsSettled bool
	Remaining      string
}

func implementationCaptureSlot(c ImplementationCommand) string {
	return filepath.Join(filepath.Dir(c.Worktree.Path), fmt.Sprintf("implementation-capture-%x", sha256.Sum256([]byte(c.Finalization.RunID))))
}

// ObserveImplementationCapture consumes original intent/native/retention
// receipts. It does not create a slot, tag, ref, lock or completion receipt.
func ObserveImplementationCapture(ctx context.Context, c ImplementationCommand) (ImplementationCaptureObservation, error) {
	var out ImplementationCaptureObservation
	intent, slot, found, err := readImplementationCaptureIntent(c)
	if err != nil || !found {
		return out, err
	}
	out.Remaining = "capture"
	ref, raw, found, err := readImplementationCaptureReceipt(ctx, intent, slot)
	if err != nil {
		return out, err
	}
	if found {
		out.Reference, out.Digest = ref, sha256.Sum256(raw)
	}
	if err = captureGitProcessesSettled(intent, slot); err != nil {
		out.Remaining = "native_git_unknown"
		return out, nil
	}
	removed, err := captureLockRemovalSealed(intent, slot)
	if err != nil {
		return out, err
	}
	if removed {
		out.EffectsSettled = found
		out.Remaining = "capture_receipt"
		if found {
			out.Remaining = ""
		}
		return out, nil
	}
	lock, err := captureIndexLockPath(ctx, c.Worktree)
	if err != nil {
		return out, err
	}
	f, err := inspectGitIndexLock(lock)
	if errors.Is(err, os.ErrNotExist) {
		if found {
			out.Remaining = "capture_cleanup_receipt"
		}
		return out, nil
	}
	if err != nil {
		return out, err
	}
	defer f.Close()
	if err = validateCaptureLockFile(intent, slot, f); err != nil {
		return out, err
	}
	out.Remaining = "managed_index_lock"
	return out, nil
}

func retainCapturedImplementation(ctx context.Context, c ImplementationCommand, a ImplementationArtifact, lease WorktreeLeasePort) (ImplementationReference, error) {
	intent, slot, err := ensureImplementationCaptureIntent(ctx, c, a, lease)
	if err != nil {
		return ImplementationReference{}, err
	}
	observed, err := ObserveImplementationCapture(ctx, c)
	if err != nil {
		return ImplementationReference{}, err
	}
	if observed.EffectsSettled {
		return observed.Reference, nil
	}
	if observed.Remaining == "capture_receipt" || observed.Remaining == "capture_cleanup_receipt" {
		return completeCaptureReceipt(ctx, intent, slot, observed, lease)
	}
	f, err := acquireCaptureIndexLock(ctx, intent, slot, lease)
	if err != nil {
		return ImplementationReference{}, err
	}
	defer f.Close()
	ref := observed.Reference
	if ref == (ImplementationReference{}) {
		ref, err = retainCaptureGit(ctx, intent, slot, lease)
		if err != nil {
			return ImplementationReference{}, err
		}
		if err = validateImplementationSourceCheckout(ctx, c.Worktree, c.Commit, c.ExcludedInventory); err != nil {
			return ImplementationReference{}, err
		}
		if err = writeCandidateRecord(filepath.Join(slot, "receipt.json"), ref); err != nil {
			return ImplementationReference{}, err
		}
	}
	if err = releaseCaptureIndexLock(ctx, intent, slot, f, lease); err != nil {
		return ImplementationReference{}, err
	}
	return ref, nil
}

func completeCaptureReceipt(ctx context.Context, intent implementationCaptureIntent, slot string, observed ImplementationCaptureObservation, lease WorktreeLeasePort) (ImplementationReference, error) {
	if err := validateCaptureAuthority(ctx, intent, slot, lease); err != nil {
		return ImplementationReference{}, err
	}
	if observed.Remaining == "capture_receipt" {
		ref, found, err := observeRetainedImplementation(ctx, intent.Command.Worktree.GitRepository, intent.Artifact)
		if err != nil || !found {
			return ImplementationReference{}, errors.Join(ErrGitOwnerUnknown, err)
		}
		return ref, writeCandidateRecord(filepath.Join(slot, "receipt.json"), ref)
	}
	path, err := captureIndexLockPath(ctx, intent.Command.Worktree)
	if err != nil {
		return ImplementationReference{}, err
	}
	if _, err = os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return ImplementationReference{}, errors.Join(ErrGitOwnerUnknown, err)
	}
	if err = lease.Validate(ctx, intent.Command.Worktree.Origin, path); err != nil {
		return ImplementationReference{}, err
	}
	return observed.Reference, sealCaptureLockRemoval(intent, slot)
}

func ensureImplementationCaptureIntent(ctx context.Context, c ImplementationCommand, a ImplementationArtifact, lease WorktreeLeasePort) (implementationCaptureIntent, string, error) {
	slot := implementationCaptureSlot(c)
	if lease.Validate == nil {
		return implementationCaptureIntent{}, slot, ErrConflict
	}
	if err := lease.Validate(ctx, c.Worktree.Origin, slot); err != nil {
		return implementationCaptureIntent{}, slot, err
	}
	if err := os.Mkdir(slot, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return implementationCaptureIntent{}, slot, err
	}
	previous, _, found, err := readImplementationCaptureIntent(c)
	if err != nil {
		return previous, slot, err
	}
	if found {
		if !reflect.DeepEqual(previous.Artifact, a) {
			return previous, slot, ErrConflict
		}
		return previous, slot, validateCaptureAuthority(ctx, previous, slot, lease)
	}
	identity, err := identifyGitAllocation(c.Worktree, slot)
	if err != nil {
		return previous, slot, err
	}
	var nonce [32]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return previous, slot, err
	}
	intent := implementationCaptureIntent{Command: c, Artifact: a, Allocation: identity, Nonce: hex.EncodeToString(nonce[:])}
	return intent, slot, writeCandidateRecord(filepath.Join(slot, "intent.json"), intent)
}

func readImplementationCaptureIntent(c ImplementationCommand) (implementationCaptureIntent, string, bool, error) {
	var intent implementationCaptureIntent
	slot := implementationCaptureSlot(c)
	raw, err := os.ReadFile(filepath.Join(slot, "intent.json"))
	if errors.Is(err, os.ErrNotExist) {
		return intent, slot, false, nil
	}
	if err != nil || json.Unmarshal(raw, &intent) != nil || intent.Command != c || len(intent.Nonce) != 64 {
		return intent, slot, false, errors.Join(ErrConflict, err)
	}
	identity, err := identifyGitAllocation(c.Worktree, slot)
	if err != nil || identity != intent.Allocation {
		return intent, slot, true, errors.Join(ErrConflict, err)
	}
	return intent, slot, true, nil
}

func readImplementationCaptureReceipt(ctx context.Context, intent implementationCaptureIntent, slot string) (ImplementationReference, []byte, bool, error) {
	var ref ImplementationReference
	raw, err := os.ReadFile(filepath.Join(slot, "receipt.json"))
	if errors.Is(err, os.ErrNotExist) {
		return ref, nil, false, nil
	}
	if err != nil || json.Unmarshal(raw, &ref) != nil {
		return ref, nil, false, errors.Join(ErrConflict, err)
	}
	a, err := ReadImplementation(ctx, intent.Command.Worktree.GitRepository, ref)
	if err != nil || !reflect.DeepEqual(a, intent.Artifact) {
		return ref, nil, false, errors.Join(ErrConflict, err)
	}
	return ref, raw, true, nil
}

func retainCaptureGit(ctx context.Context, intent implementationCaptureIntent, slot string, lease WorktreeLeasePort) (ImplementationReference, error) {
	r := intent.Command.Worktree
	if ref, found, err := observeRetainedImplementation(ctx, r.GitRepository, intent.Artifact); err != nil || found {
		return ref, err
	}
	raw, err := json.Marshal(intent.Artifact)
	if err != nil {
		return ImplementationReference{}, err
	}
	path := filepath.Join(slot, "tag.txt")
	if err = writeCaptureTag(path, []byte(implementationTag(intent.Artifact, raw)+"\n")); err != nil {
		return ImplementationReference{}, err
	}
	step := gitOwnerStep{Worktree: r, Slot: slot, Name: "capture-tag", Repository: r.GitRepository, Args: []string{"-c", "core.fsync=loose-object,reference", "-c", "core.fsyncMethod=fsync", "hash-object", "-t", "tag", "-w", "--", path}}
	object, err := gitOwnerCommand(ctx, step, lease)
	if err != nil || !exactGitOID(object) {
		return ImplementationReference{}, errors.Join(ErrConflict, err)
	}
	ref := ImplementationReference{Object: object, Digest: sha256.Sum256(raw)}
	if err = rejectSymbolicImplementationPin(ctx, r.GitRepository, ref); err != nil {
		return ImplementationReference{}, err
	}
	step.Name = "capture-pin"
	step.Args = []string{"-c", "core.fsync=loose-object,reference", "-c", "core.fsyncMethod=fsync", "update-ref", "--no-deref", implementationRef(ref), ref.Object, strings.Repeat("0", len(ref.Object))}
	if _, err = gitOwnerCommand(ctx, step, lease); err != nil {
		return ImplementationReference{}, err
	}
	_, err = ReadImplementation(ctx, r.GitRepository, ref)
	return ref, err
}

func writeCaptureTag(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		previous, e := os.ReadFile(path)
		if e != nil || !bytes.Equal(previous, data) {
			return errors.Join(ErrConflict, e)
		}
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Sync(), f.Close())
}

func observeRetainedImplementation(ctx context.Context, repo string, a ImplementationArtifact) (ImplementationReference, bool, error) {
	raw, err := json.Marshal(a)
	if err != nil {
		return ImplementationReference{}, false, err
	}
	ref := ImplementationReference{Digest: sha256.Sum256(raw)}
	out, err := worktreeCommand(ctx, repo, "for-each-ref", "--format=%(refname)%09%(symref)%09%(objectname)", "--", implementationRef(ref))
	if err != nil {
		return ref, false, err
	}
	if out == "" {
		return ref, false, nil
	}
	fields := strings.Split(out, "\t")
	if len(fields) != 3 || fields[0] != implementationRef(ref) || fields[1] != "" || !exactGitOID(fields[2]) {
		return ref, false, ErrConflict
	}
	ref.Object = fields[2]
	actual, err := ReadImplementation(ctx, repo, ref)
	if err != nil || !reflect.DeepEqual(actual, a) {
		return ref, false, errors.Join(ErrConflict, err)
	}
	return ref, true, nil
}
