package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type PreservedSourceWorkspaceCommand struct {
	Project, Workflow, ContextKey, Command string
	Binding                                PreservedSourceBinding
	Worktree                               WorktreeReceipt
}

type PreservedSourceWorkspaceReceipt struct {
	Command         PreservedSourceWorkspaceCommand
	Preservation    WorkPreservation
	SourceWorkspace PreservedSourceWorkspace
	Digest          [32]byte
}

// QueryPreservedSourceWorkspace returns the authenticated sealed code source
// for allocation planning. It reads only current-owner evidence and has no
// restore, source filesystem, implicit Session, or dispatch effects.
func (s *Store) QueryPreservedSourceWorkspace(ctx context.Context, project, workflow string, binding PreservedSourceBinding) (out PreservedSourceWorkspace, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if _, e := preservedSourceAdmission(ctx, tx, project, workflow, binding.AccountingContext, &binding); e != nil {
			return e
		}
		var raw []byte
		if e := tx.QueryRowContext(ctx, `SELECT seal FROM studio_preserved_sources WHERE source=?`, binding.Source).Scan(&raw); e != nil {
			return e
		}
		var seal PreservedSourceSeal
		if json.Unmarshal(raw, &seal) != nil || seal.Digest != binding.SealDigest {
			return ErrConflict
		}
		for _, workspace := range seal.Workspaces {
			if workspace.Execution == binding.WorkspaceExecution && workspace.Preservation.Workflow == binding.SourceWorkflow {
				out = workspace
				return nil
			}
		}
		return ErrConflict
	})
	return out, err
}

// PreparePreservedSourceWorkspace restores only into the authenticated current
// allocation. All writes use ordinary native Git receipts and its live lease;
// the original allocator/lease/origin is never used to execute a new effect.
func (s *Store) PreparePreservedSourceWorkspace(ctx context.Context, c PreservedSourceWorkspaceCommand, lease WorktreeLeasePort) (out PreservedSourceWorkspaceReceipt, err error) {
	if !validKey(c.Command) || !validKey(c.Workflow) || !validIdentityText(c.ContextKey) || lease.Validate == nil {
		return out, ErrConflict
	}
	slot := filepath.Join(filepath.Dir(c.Worktree.Path), fmt.Sprintf("preserved-source-%x", sha256.Sum256([]byte(c.Command))))
	receiptPath := filepath.Join(slot, "receipt.json")
	if raw, e := os.ReadFile(receiptPath); e == nil {
		if json.Unmarshal(raw, &out) != nil || !samePreservedWorkspaceCommand(out.Command, c) {
			return out, ErrConflict
		}
		return out, nil
	} else if !errors.Is(e, os.ErrNotExist) {
		return out, e
	}
	if err = lease.Validate(ctx, c.Worktree.Origin, c.Worktree.Path); err != nil {
		return out, err
	}
	source, err := s.QueryPreservedSourceWorkspace(ctx, c.Project, c.Workflow, c.Binding)
	if err != nil {
		return out, err
	}
	if err = preparePreservedWorkspaceIntent(ctx, c, source, slot, lease); err != nil {
		return out, err
	}
	if err = restorePreservedSourceGit(ctx, c, source, slot, lease); err != nil {
		return out, err
	}
	preservation, err := PreserveWorkflowTree(ctx, c.Worktree, c.Workflow, c.ContextKey, c.Command, source.Head, source.Preservation.Tree, lease)
	if err != nil {
		return out, err
	}
	out = PreservedSourceWorkspaceReceipt{Command: c, Preservation: preservation, SourceWorkspace: source}
	raw, _ := json.Marshal(out)
	out.Digest = sha256.Sum256(raw)
	err = writeCandidateRecord(receiptPath, out)
	return out, err
}

func samePreservedWorkspaceCommand(a, b PreservedSourceWorkspaceCommand) bool {
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return string(left) == string(right)
}

func preparePreservedWorkspaceIntent(ctx context.Context, c PreservedSourceWorkspaceCommand, source PreservedSourceWorkspace, slot string, lease WorktreeLeasePort) error {
	path := filepath.Join(slot, "intent.json")
	if raw, err := os.ReadFile(path); err == nil {
		var prior PreservedSourceWorkspaceCommand
		if json.Unmarshal(raw, &prior) != nil || !samePreservedWorkspaceCommand(prior, c) {
			return ErrConflict
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := validateOwnedWorktree(ctx, c.Worktree); err != nil {
		return err
	}
	head, err := worktreeCommand(ctx, c.Worktree.Path, "rev-parse", "--verify", "HEAD")
	if err != nil || head != source.Head {
		return errors.Join(ErrConflict, err)
	}
	dirty, err := worktreeCommand(ctx, c.Worktree.Path, "status", "--porcelain", "--untracked-files=all")
	if err != nil || dirty != "" {
		return errors.Join(ErrConflict, err)
	}
	if err = lease.Validate(ctx, c.Worktree.Origin, slot); err != nil {
		return err
	}
	if err = os.MkdirAll(slot, 0700); err != nil {
		return err
	}
	return writeCandidateRecord(path, c)
}

func restorePreservedSourceGit(ctx context.Context, c PreservedSourceWorkspaceCommand, source PreservedSourceWorkspace, slot string, lease WorktreeLeasePort) error {
	step := gitOwnerStep{Worktree: c.Worktree, Slot: slot, Repository: c.Worktree.GitRepository, Name: "source-objects", Args: []string{"-c", "protocol.file.allow=always", "fetch", "--no-tags", "--no-write-fetch-head", "--no-auto-maintenance", source.Repository, source.Preservation.Commit, source.Preservation.IndexCommit}}
	if _, err := gitOwnerCommand(ctx, step, lease); err != nil {
		return err
	}
	step.Repository = c.Worktree.Path
	step.Name = "source-index"
	step.Args = []string{"read-tree", source.Preservation.IndexCommit}
	if _, err := gitOwnerCommand(ctx, step, lease); err != nil {
		return err
	}
	step.Name = "source-workspace"
	step.Args = []string{"restore", "--source=" + source.Preservation.Commit, "--worktree", "--", "."}
	_, err := gitOwnerCommand(ctx, step, lease)
	return err
}
