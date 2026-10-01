package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// WorkPreservation is a Git receipt, not a declaration that work is complete.
// Flow alone turns the receipt into a completion checkpoint. Stop/handoff uses
// the same retention operation without advancing any work unit.
type WorkPreservation struct {
	Workflow, ContextKey, Command, Commit, Tree, Reference string
	IndexTree, IndexCommit                                 string
}

type workPreservationIntent struct {
	Workflow, ContextKey, Command, Head, Tree, Parent, OldRef string
	Worktree                                                  WorktreeReceipt
	IndexTree, IndexCommit                                    string
}

// PreserveWorkflowWork snapshots tracked and non-ignored untracked work using
// the existing prospective-tree operation. The original index/HEAD are untouched.
// The caller must hold the exclusive workspace lease after stopping its writer.
func PreserveWorkflowWork(ctx context.Context, w WorktreeReceipt, workflow, contextKey, command string, lease WorktreeLeasePort) (WorkPreservation, error) {
	head, tree, err := prospectiveImplementationTree(ctx, w, lease)
	if err != nil {
		return WorkPreservation{}, err
	}
	return PreserveWorkflowTree(ctx, w, workflow, contextKey, command, head, tree, lease)
}

// PreserveWorkflowTree retains a sealed submission tree before Flow completion.
// All mutating Git steps use durable native process receipts, so Git success
// followed by DB/command interruption reopens the same object and private ref.
func PreserveWorkflowTree(ctx context.Context, w WorktreeReceipt, workflow, contextKey, command, head, tree string, lease WorktreeLeasePort) (WorkPreservation, error) {
	if !validKey(workflow) || !validIdentityText(contextKey) || !validKey(command) || !exactGitOID(head) || !exactGitOID(tree) || lease.Validate == nil {
		return WorkPreservation{}, ErrConflict
	}
	slot := workflowPreservationSlot(w, workflow, contextKey, command)
	if err := lease.Validate(ctx, w.Origin, slot); err != nil {
		return WorkPreservation{}, err
	}
	if err := os.MkdirAll(slot, 0700); err != nil {
		return WorkPreservation{}, err
	}
	intent, err := prepareWorkPreservation(ctx, w, workflow, contextKey, command, head, tree, slot, lease)
	if err != nil {
		return WorkPreservation{}, err
	}
	return retainWorkPreservation(ctx, intent, slot, lease)
}

// WorkflowCheckpointReference is the private ref for one exact work context.
func WorkflowCheckpointReference(workflow, contextKey string) string {
	return fmt.Sprintf("refs/theora/checkpoints/%x", sha256.Sum256([]byte(workflow+"\x00"+contextKey)))
}

func prepareWorkPreservation(ctx context.Context, w WorktreeReceipt, workflow, contextKey, command, head, tree, slot string, lease WorktreeLeasePort) (workPreservationIntent, error) {
	path := filepath.Join(slot, "intent.json")
	var intent workPreservationIntent
	raw, err := os.ReadFile(path)
	if err == nil {
		if json.Unmarshal(raw, &intent) != nil || !matchesWorkPreservation(intent, w, workflow, contextKey, command) || intent.Head != head || intent.Tree != tree {
			return intent, ErrConflict
		}
		return intent, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return intent, err
	}
	ref := WorkflowCheckpointReference(workflow, contextKey)
	old, err := worktreeCommand(ctx, w.GitRepository, "for-each-ref", "--format=%(objectname)%09%(symref)", ref)
	if err != nil {
		return intent, err
	}
	if old != "" && !exactGitOID(old) {
		return intent, ErrConflict
	}
	parent := old
	if parent == "" {
		parent = head
	}
	intent = workPreservationIntent{Workflow: workflow, ContextKey: contextKey, Command: command, Head: head, Tree: tree, Parent: parent, OldRef: old, Worktree: w}
	intent.IndexTree, intent.IndexCommit, err = preserveWorkflowIndex(ctx, w, head, slot, lease)
	if err != nil {
		return intent, err
	}
	return intent, writeCandidateRecord(path, intent)
}

func retainWorkPreservation(ctx context.Context, intent workPreservationIntent, slot string, lease WorktreeLeasePort) (WorkPreservation, error) {
	w := intent.Worktree
	out := WorkPreservation{Workflow: intent.Workflow, ContextKey: intent.ContextKey, Command: intent.Command, Tree: intent.Tree, Reference: WorkflowCheckpointReference(intent.Workflow, intent.ContextKey), IndexTree: intent.IndexTree, IndexCommit: intent.IndexCommit}
	parentTree, err := worktreeCommand(ctx, w.GitRepository, "rev-parse", "--verify", intent.Parent+"^{tree}")
	if err != nil {
		return out, err
	}
	out.Commit = intent.Parent
	step := gitOwnerStep{Worktree: w, Slot: slot, Repository: w.GitRepository}
	parents, err := worktreeCommand(ctx, w.GitRepository, "rev-list", "--parents", "-n", "1", intent.Parent)
	if err != nil {
		return out, err
	}
	indexChanged := intent.IndexCommit != intent.Head && !slices.Contains(strings.Fields(parents)[1:], intent.IndexCommit)
	if parentTree != intent.Tree || indexChanged {
		step.Name = "checkpoint-commit"
		step.Args = []string{"-c", "core.fsync=loose-object", "-c", "core.fsyncMethod=fsync", "commit-tree", intent.Tree, "-p", intent.Parent, "-m", "Theora private checkpoint " + intent.Command}
		if intent.IndexCommit != intent.Head {
			step.Args = append(step.Args, "-p", intent.IndexCommit)
		}
		step.Environment = []string{"GIT_AUTHOR_NAME=Studio", "GIT_AUTHOR_EMAIL=studio@localhost", "GIT_COMMITTER_NAME=Studio", "GIT_COMMITTER_EMAIL=studio@localhost", "GIT_AUTHOR_DATE=@0 +0000", "GIT_COMMITTER_DATE=@0 +0000"}
		out.Commit, err = gitOwnerCommand(ctx, step, lease)
		if err != nil || !exactGitOID(out.Commit) {
			return out, errors.Join(ErrConflict, err)
		}
	}
	old := intent.OldRef
	if old == "" {
		old = strings.Repeat("0", len(out.Commit))
	}
	step.Name, step.Environment = "checkpoint-pin", nil
	step.Args = []string{"-c", "core.fsync=loose-object,reference", "-c", "core.fsyncMethod=fsync", "update-ref", "--no-deref", out.Reference, out.Commit, old}
	if _, err = gitOwnerCommand(ctx, step, lease); err != nil {
		return out, err
	}
	return out, writeCandidateRecord(filepath.Join(slot, "receipt.json"), out)
}

func workflowPreservationSlot(w WorktreeReceipt, workflow, contextKey, command string) string {
	return filepath.Join(filepath.Dir(w.Path), fmt.Sprintf("work-checkpoint-%x", sha256.Sum256([]byte(workflow+"\x00"+contextKey+"\x00"+command))))
}

// ReadWorkflowPreservation reconstructs the receipt from durable native Git
// evidence even if the caller died after pinning the commit but before writing
// receipt.json or settling Flow. It never starts a Git effect under an old lease.
func ReadWorkflowPreservation(ctx context.Context, w WorktreeReceipt, workflow, contextKey, command string) (WorkPreservation, error) {
	slot := workflowPreservationSlot(w, workflow, contextKey, command)
	raw, err := os.ReadFile(filepath.Join(slot, "intent.json"))
	if err != nil {
		return WorkPreservation{}, errors.Join(ErrGitOwnerUnknown, err)
	}
	var intent workPreservationIntent
	if json.Unmarshal(raw, &intent) != nil || !matchesWorkPreservation(intent, w, workflow, contextKey, command) {
		return WorkPreservation{}, errors.Join(ErrConflict, err)
	}
	pin, found, err := readGitOwnerStep(slot, "checkpoint-pin")
	if err != nil || !found {
		return WorkPreservation{}, errors.Join(ErrGitOwnerUnknown, err)
	}
	if _, err = gitOwnerProcessResult(pin.Step, pin.Process); err != nil {
		return WorkPreservation{}, err
	}
	if pin.Step.Worktree != w || len(pin.Step.Args) != 9 || pin.Step.Args[6] != WorkflowCheckpointReference(workflow, contextKey) || !exactGitOID(pin.Step.Args[7]) {
		return WorkPreservation{}, ErrConflict
	}
	commit := pin.Step.Args[7]
	tree, err := worktreeCommand(ctx, w.GitRepository, "rev-parse", "--verify", commit+"^{tree}")
	if err != nil || tree != intent.Tree {
		return WorkPreservation{}, errors.Join(ErrConflict, err)
	}
	return WorkPreservation{Workflow: workflow, ContextKey: contextKey, Command: command, Commit: commit, Tree: tree, Reference: WorkflowCheckpointReference(workflow, contextKey), IndexTree: intent.IndexTree, IndexCommit: intent.IndexCommit}, nil
}

func matchesWorkPreservation(i workPreservationIntent, w WorktreeReceipt, workflow, key, command string) bool {
	return [3]string{i.Workflow, i.ContextKey, i.Command} == [3]string{workflow, key, command} && i.Worktree == w
}

func preserveWorkflowIndex(ctx context.Context, w WorktreeReceipt, head, slot string, lease WorktreeLeasePort) (string, string, error) {
	if err := validateSubmissionIndex(ctx, w.Path, ""); err != nil {
		return "", "", err
	}
	index := filepath.Join(slot, "staged-index")
	if _, err := os.Stat(index); errors.Is(err, os.ErrNotExist) {
		raw, err := os.ReadFile(filepath.Join(w.GitDir, "index"))
		if err != nil {
			return "", "", err
		}
		if err = os.WriteFile(index, raw, 0600); err != nil {
			return "", "", err
		}
	} else if err != nil {
		return "", "", err
	}
	if err := validateSubmissionIndex(ctx, w.Path, index); err != nil {
		return "", "", err
	}
	step := gitOwnerStep{Worktree: w, Slot: slot, Repository: w.Path, Name: "checkpoint-index-tree", Args: []string{"write-tree"}, Environment: []string{"GIT_INDEX_FILE=" + index}}
	tree, err := gitOwnerCommand(ctx, step, lease)
	if err != nil {
		return "", "", err
	}
	headTree, err := worktreeCommand(ctx, w.GitRepository, "rev-parse", "--verify", head+"^{tree}")
	if err != nil || tree == headTree {
		return tree, head, err
	}
	step.Name, step.Repository = "checkpoint-index-commit", w.GitRepository
	step.Args = []string{"-c", "core.fsync=loose-object", "-c", "core.fsyncMethod=fsync", "commit-tree", tree, "-p", head, "-m", "Theora preserved index"}
	step.Environment = []string{"GIT_AUTHOR_NAME=Studio", "GIT_AUTHOR_EMAIL=studio@localhost", "GIT_COMMITTER_NAME=Studio", "GIT_COMMITTER_EMAIL=studio@localhost", "GIT_AUTHOR_DATE=@0 +0000", "GIT_COMMITTER_DATE=@0 +0000"}
	commit, err := gitOwnerCommand(ctx, step, lease)
	return tree, commit, err
}
