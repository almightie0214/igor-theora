package studio

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
)

type PreservedSourceGitBaseCommand struct {
	Project, Workflow, Command string
	Binding                    PreservedSourceBinding
	Worktree                   WorktreeCommand
}

// PreparePreservedSourceGitBase imports only authenticated preserved objects
// into the current repository before allocation needs its exact base commit.
// Its native process owns an effect receipt directory, not a claimed checkout.
// The current port must authenticate both receipt paths and repository authority.
func (s *Store) PreparePreservedSourceGitBase(ctx context.Context, c PreservedSourceGitBaseCommand, current func(context.Context, []string) error) (PreservedSourceWorkspace, error) {
	if current == nil || !validKey(c.Command) {
		return PreservedSourceWorkspace{}, ErrConflict
	}
	source, err := s.QueryPreservedSourceWorkspace(ctx, c.Project, c.Workflow, c.Binding)
	if err != nil {
		return source, err
	}
	slot := filepath.Join(c.Worktree.Root, fmt.Sprintf("preserved-source-base-%x", sha256.Sum256([]byte(c.Command))))
	if err = current(ctx, []string{slot}); err != nil {
		return source, err
	}
	if err = os.MkdirAll(slot, 0700); err != nil {
		return source, err
	}
	// Git's existing native owner carries the current execution origin through
	// an actual receipt directory. No allocation or ownership row is fabricated.
	scope := WorktreeReceipt{Origin: c.Worktree.Origin, Path: slot, GitRepository: c.Worktree.GitRepository}
	lease := WorktreeLeasePort{Validate: func(ctx context.Context, origin WorktreeOrigin, path string) error {
		if origin != c.Worktree.Origin {
			return ErrConflict
		}
		return current(ctx, []string{path})
	}}
	step := gitOwnerStep{Worktree: scope, Slot: slot, Repository: c.Worktree.GitRepository, Name: "source-base", Args: []string{"-c", "protocol.file.allow=always", "fetch", "--no-tags", "--no-write-fetch-head", "--no-auto-maintenance", source.Repository, source.Head, source.Preservation.Commit, source.Preservation.IndexCommit}}
	_, err = gitOwnerCommand(ctx, step, lease)
	return source, err
}
