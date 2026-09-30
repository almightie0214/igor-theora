package studio

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// This is a read-only original native receipt shape. Original Origin bytes are
// deliberately opaque; they are never admitted as a current WorktreeOrigin.
type originalNativeAllocation struct {
	Origin                                                                       json.RawMessage
	GitRepository, CommonDir, Path, BaseCommit, WorktreeBranchRef, Owner, GitDir string
}

func readOriginalNativeWorkspacePreservation(ctx context.Context, w PreservedSourceWorkspace, workflow, run string) (out PreservedSourceWorkspace, evidence []PreservedSourceEvidence, err error) {
	out = w
	allocationPath := filepath.Join(filepath.Dir(w.Path), "receipt.json")
	allocationRaw, err := os.ReadFile(allocationPath)
	if err != nil {
		return out, nil, err
	}
	var allocation originalNativeAllocation
	if json.Unmarshal(allocationRaw, &allocation) != nil || allocation.Path != w.Path || !validKey(workflow) || !validKey(run) {
		return out, nil, ErrConflict
	}
	gitDir, err := worktreeCommand(ctx, w.Path, "rev-parse", "--absolute-git-dir")
	if err != nil || filepath.Clean(gitDir) != filepath.Clean(allocation.GitDir) {
		return out, nil, errors.Join(ErrConflict, err)
	}
	command := "snapshot-" + run
	slot := originalNativePreservationSlot(w.Path, workflow, command)
	if _, e := os.Stat(filepath.Join(slot, "intent.json")); errors.Is(e, os.ErrNotExist) {
		command = run
		slot = originalNativePreservationSlot(w.Path, workflow, command)
	}
	preservation, evidence, err := readOriginalNativePreservation(ctx, allocation, workflow, command, slot)
	if err != nil {
		return out, evidence, err
	}
	stagedDigest, _, err := preservedFileDigest(filepath.Join(slot, "staged-index"))
	if err != nil {
		return out, evidence, errors.Join(ErrConflict, err)
	}
	staged, err := originalNativeIndexEntries(ctx, w.Path, filepath.Join(slot, "staged-index"))
	if err != nil {
		return out, evidence, err
	}
	current, err := originalNativeIndexEntries(ctx, w.Path, filepath.Join(allocation.GitDir, "index"))
	if err != nil || !bytes.Equal(staged, current) {
		return out, evidence, errors.Join(ErrConflict, err)
	}
	if err = verifyOriginalNativeSnapshotContents(ctx, w.Path, allocation.GitRepository, preservation.Tree); err != nil {
		return out, evidence, err
	}
	out.Repository = allocation.GitRepository
	out.Preservation = preservation
	evidence = append(evidence, PreservedSourceEvidence{Kind: "original_allocation", Identity: allocationPath, Digest: sha256.Sum256(allocationRaw), Raw: allocationRaw}, PreservedSourceEvidence{Kind: "original_staged_index", Identity: filepath.Join(slot, "staged-index"), Digest: stagedDigest})
	return out, evidence, nil
}

func originalNativePreservationSlot(path, workflow, command string) string {
	return filepath.Join(filepath.Dir(path), fmt.Sprintf("work-checkpoint-%x", sha256.Sum256([]byte(workflow+"/"+command))))
}

type originalPreservationIntent struct {
	Workflow, Command, Head, Tree, IndexTree, IndexCommit string
	Worktree                                              originalNativeAllocation
}
type originalNativePinStep struct {
	Slot, Name, Repository string
	Args                   []string
	Worktree               originalNativeAllocation
}

func readOriginalNativePreservation(ctx context.Context, allocation originalNativeAllocation, workflow, command, slot string) (out WorkPreservation, evidence []PreservedSourceEvidence, err error) {
	intent, intentRaw, err := readOriginalPreservationIntent(allocation, workflow, command, slot)
	if err != nil {
		return out, nil, err
	}
	step, pinRaw, receiptRaw, err := readOriginalNativePin(slot, allocation)
	if err != nil {
		return out, nil, err
	}
	ref := fmt.Sprintf("refs/theora/checkpoints/%x", sha256.Sum256([]byte(workflow)))
	if step.Args[6] != ref || !exactGitOID(step.Args[7]) {
		return out, nil, ErrConflict
	}
	commit := step.Args[7]
	tree, err := worktreeCommand(ctx, allocation.GitRepository, "rev-parse", "--verify", commit+"^{tree}")
	if err != nil || tree != intent.Tree {
		return out, nil, errors.Join(ErrConflict, err)
	}
	indexTree, err := worktreeCommand(ctx, allocation.GitRepository, "rev-parse", "--verify", intent.IndexCommit+"^{tree}")
	if err != nil || indexTree != intent.IndexTree {
		return out, nil, errors.Join(ErrConflict, err)
	}
	out = WorkPreservation{Workflow: workflow, Command: command, Commit: commit, Tree: tree, Reference: ref, IndexTree: intent.IndexTree, IndexCommit: intent.IndexCommit}
	for _, item := range []struct {
		Kind, Path string
		Raw        []byte
	}{{"original_preservation_intent", filepath.Join(slot, "intent.json"), intentRaw}, {"original_git_pin_intent", gitOwnerStepPath(slot, "checkpoint-pin", "intent"), pinRaw}, {"original_git_pin_receipt", gitOwnerStepPath(slot, "checkpoint-pin", "receipt"), receiptRaw}} {
		evidence = append(evidence, PreservedSourceEvidence{Kind: item.Kind, Identity: item.Path, Digest: sha256.Sum256(item.Raw), Raw: item.Raw})
	}
	return out, evidence, nil
}
func readOriginalPreservationIntent(allocation originalNativeAllocation, workflow, command, slot string) (intent originalPreservationIntent, raw []byte, err error) {
	raw, err = os.ReadFile(filepath.Join(slot, "intent.json"))
	if err != nil || json.Unmarshal(raw, &intent) != nil {
		return intent, nil, errors.Join(ErrConflict, err)
	}
	if intent.Workflow != workflow || intent.Command != command || intent.Worktree.Path != allocation.Path || intent.Worktree.GitDir != allocation.GitDir || string(intent.Worktree.Origin) != string(allocation.Origin) {
		return intent, nil, ErrConflict
	}
	return intent, raw, nil
}
func readOriginalNativePin(slot string, allocation originalNativeAllocation) (step originalNativePinStep, pinRaw, receiptRaw []byte, err error) {
	var pin struct {
		Step    json.RawMessage
		Process processReceipt
	}
	pinRaw, err = os.ReadFile(gitOwnerStepPath(slot, "checkpoint-pin", "intent"))
	if err != nil || json.Unmarshal(pinRaw, &pin) != nil {
		return step, nil, nil, errors.Join(ErrGitOwnerUnknown, err)
	}
	if json.Unmarshal(pin.Step, &step) != nil || step.Slot != slot || step.Name != "checkpoint-pin" || step.Worktree.Path != allocation.Path || len(step.Args) != 9 {
		return step, nil, nil, ErrConflict
	}
	receiptRaw, err = os.ReadFile(gitOwnerStepPath(slot, "checkpoint-pin", "receipt"))
	if err != nil {
		return step, nil, nil, errors.Join(ErrGitOwnerUnknown, err)
	}
	if err = verifyOriginalNativePinProcess(pinRaw, receiptRaw, pin.Process); err != nil {
		return step, nil, nil, err
	}
	return step, pinRaw, receiptRaw, nil
}
func verifyOriginalNativePinProcess(pinRaw, receiptRaw []byte, original processReceipt) error {
	var receipt gitOwnerProcessReceipt
	if json.Unmarshal(receiptRaw, &receipt) != nil {
		return ErrGitOwnerUnknown
	}
	var canonical bytes.Buffer
	if err := json.Compact(&canonical, pinRaw); err != nil {
		return err
	}
	if receipt.Intent != sha256.Sum256(canonical.Bytes()) || !sameGitOwnerProcess(original, receipt.Process) || !gitOwnerProcessSettled(receipt.Process) || receipt.Process.ExitCode != 0 {
		return ErrGitOwnerUnknown
	}
	return nil
}
func originalNativeIndexEntries(ctx context.Context, workspace, index string) ([]byte, error) {
	cmd := newWorktreeGitCommand(ctx, workspace, "ls-files", "--stage", "-z")
	cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index, "GIT_OPTIONAL_LOCKS=0")
	return runWorktreeGit(cmd)
}

func verifyOriginalNativeSnapshotContents(ctx context.Context, workspace, repository, tree string) error {
	blobs, err := originalNativeSnapshotBlobs(ctx, repository, tree)
	if err != nil {
		return err
	}
	files, err := worktreeCommand(ctx, workspace, "ls-files", "--cached", "--others", "--exclude-standard", "-z")
	if err != nil {
		return err
	}
	for path := range strings.SplitSeq(files, "\x00") {
		if path == "" {
			continue
		}
		digest, exists, e := originalNativeGitBlob(filepath.Join(workspace, filepath.FromSlash(path)))
		if e != nil {
			return e
		}
		if !exists {
			continue
		}
		if blobs[path] != digest {
			return errors.New("original preservation does not contain latest workspace bytes")
		}
		delete(blobs, path)
	}
	if len(blobs) != 0 {
		return errors.New("original preservation contains removed workspace files")
	}
	return nil
}

func originalNativeSnapshotBlobs(ctx context.Context, repository, tree string) (map[string]string, error) {
	format, err := worktreeCommand(ctx, repository, "rev-parse", "--show-object-format")
	if err != nil || format != "sha1" {
		return nil, errors.Join(errors.New("original snapshot object format unsupported"), err)
	}
	listing, err := worktreeCommand(ctx, repository, "ls-tree", "-rz", "--full-tree", tree)
	if err != nil {
		return nil, err
	}
	blobs := map[string]string{}
	for entry := range strings.SplitSeq(listing, "\x00") {
		if entry == "" {
			continue
		}
		header, path, found := strings.Cut(entry, "\t")
		parts := strings.Fields(header)
		if !found || len(parts) != 3 || parts[1] != "blob" {
			return nil, errors.New("original snapshot contains unsupported non-file entry")
		}
		blobs[path] = parts[2]
	}
	return blobs, nil
}

func originalNativeGitBlob(path string) (string, bool, error) {
	stat, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	var raw []byte
	if stat.Mode()&os.ModeSymlink != 0 {
		target, e := os.Readlink(path)
		if e != nil {
			return "", false, e
		}
		raw = []byte(target)
	} else {
		raw, err = os.ReadFile(path)
		if err != nil {
			return "", false, err
		}
	}
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(raw))
	_, _ = h.Write(raw)
	return hex.EncodeToString(h.Sum(nil)), true, nil
}
