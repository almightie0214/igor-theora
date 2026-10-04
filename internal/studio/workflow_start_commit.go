package studio

import (
	"context"
	"strings"
)

// ResolveWorkflowStartCommit observes operator-selected Git content without
// touching the old checkout or index. Flow freezes this OID in its Start receipt.
func ResolveWorkflowStartCommit(ctx context.Context, repository, reference string) (string, error) {
	if !exactGitOID(reference) {
		if !strings.HasPrefix(reference, "refs/") {
			return "", ErrConflict
		}
		if _, err := worktreeCommand(ctx, repository, "check-ref-format", reference); err != nil {
			return "", err
		}
	}
	commit, err := worktreeCommand(ctx, repository, "rev-parse", "--verify", "--end-of-options", reference+"^{commit}")
	if err != nil {
		return "", err
	}
	if !exactGitOID(commit) {
		return "", ErrConflict
	}
	return commit, nil
}
