package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func validateImplementationCheckout(ctx context.Context, r WorktreeReceipt, commit string) error {
	return validateImplementationCheckoutScope(ctx, r, commit, nil)
}

func validateImplementationSourceCheckout(ctx context.Context, r WorktreeReceipt, commit string, excluded ExcludedInventory) error {
	return validateImplementationCheckoutScope(ctx, r, commit, &excluded)
}

func validateImplementationCheckoutScope(ctx context.Context, r WorktreeReceipt, commit string, excluded *ExcludedInventory) error {
	head, err := worktreeCommand(ctx, r.Path, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return err
	}
	if head != commit {
		return fmt.Errorf("implementation commit is not the owned HEAD: %w", ErrConflict)
	}
	shallow, err := worktreeCommand(ctx, r.Path, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return err
	}
	if shallow != "false" {
		return fmt.Errorf("implementation requires complete local Git history: %w", ErrConflict)
	}
	if _, err = os.Stat(filepath.Join(r.CommonDir, "objects", "info", "alternates")); err == nil {
		return fmt.Errorf("implementation cannot retain externally owned alternate objects: %w", ErrConflict)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Hidden index flags can make status report clean while tracked bytes differ.
	entries, err := worktreeCommand(ctx, r.Path, "ls-files", "-v", "-z")
	if err != nil {
		return err
	}
	for _, entry := range strings.Split(entries, "\x00") {
		if entry != "" && !strings.HasPrefix(entry, "H ") {
			return fmt.Errorf("implementation has hidden or unmerged index entries: %w", ErrConflict)
		}
	}
	ignoredMode := "--ignored=matching"
	if excluded != nil {
		ignoredMode = "--ignored=no"
	}
	status, err := submissionGit(ctx, r.Path, "", nil, "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false", "status", "--porcelain=v1", "-z", "--untracked-files=all", ignoredMode, "--ignore-submodules=none")
	if err != nil {
		return err
	}
	if status != "" {
		return fmt.Errorf("implementation has uncaptured staged, dirty, untracked or ignored changes: %w", ErrConflict)
	}
	if err := validateSourceExcludedInventory(ctx, r.Path, excluded); err != nil {
		return err
	}
	return rejectImplementationGitlinks(ctx, r.Path, commit)
}

func validateSourceExcludedInventory(ctx context.Context, repo string, excluded *ExcludedInventory) error {
	if excluded == nil {
		return nil
	}
	observed, err := observeExcludedInventory(ctx, repo)
	if err != nil || observed != *excluded {
		return errors.Join(ErrConflict, err)
	}
	return nil
}

func rejectImplementationGitlinks(ctx context.Context, repo, commit string) error {
	entries, err := worktreeCommand(ctx, repo, "ls-tree", "-r", "-z", commit)
	if err != nil {
		return err
	}
	for _, entry := range strings.Split(entries, "\x00") {
		if strings.HasPrefix(entry, "160000 ") || strings.HasPrefix(entry, "120000 ") {
			return fmt.Errorf("implementation requires regular retained source blobs: %w", ErrConflict)
		}
	}
	return nil
}

func implementationRef(ref ImplementationReference) string {
	return fmt.Sprintf("refs/studio/implementations/%x", ref.Digest)
}

// A symbolic pin is foreign even if it currently resolves to the right object.
// Exit 1 means a direct or absent ref; other failures are not absence evidence.
// --no-deref on creation separately prevents mutation through a concurrent symref.
func rejectSymbolicImplementationPin(ctx context.Context, repo string, ref ImplementationReference) error {
	cmd := newWorktreeGitCommand(ctx, repo, "symbolic-ref", "--quiet", "--no-recurse", implementationRef(ref))
	out, err := runWorktreeGit(cmd)
	if err == nil {
		return errors.New("symbolic implementation retention ref rejected")
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil
	}
	return fmt.Errorf("inspect implementation retention ref: %w: %s", err, out)
}

func implementationTag(a ImplementationArtifact, raw []byte) string {
	return "object " + a.Commit + "\ntype commit\ntag studio-implementation\ntagger Studio <studio@localhost> 0 +0000\n\n" + string(raw)
}

func implementationTagPayload(tag string) ([]byte, error) {
	_, raw, ok := strings.Cut(tag, "\n\n")
	if !ok {
		return nil, errors.New("invalid implementation tag")
	}
	return []byte(raw), nil
}

func validateImplementationArtifact(ctx context.Context, repo string, a ImplementationArtifact, tag string) error {
	if !exactGitOID(a.Commit) || !exactGitOID(a.Tree) || !exactGitOID(a.Base) || a.Provenance.Epoch <= 0 || a.Provenance.FinalizationEpoch <= 0 {
		return errors.New("invalid implementation identity")
	}
	p := a.Provenance
	if !validIdentityText(p.WorkUnit) || !validIdentityText(p.FinalizationWorkUnit) {
		return errors.New("invalid implementation work provenance")
	}
	for _, value := range []string{p.Project, p.Goal, p.Task, p.RunID, p.WorktreeOwner, string(p.SourceAgentRun), p.FinalizationRunID} {
		if !validKey(value) {
			return errors.New("invalid implementation provenance")
		}
	}
	raw, err := json.Marshal(a)
	if err != nil || implementationTag(a, raw) != tag {
		return errors.New("noncanonical implementation evidence")
	}
	tree, err := worktreeCommand(ctx, repo, "rev-parse", "--verify", a.Commit+"^{tree}")
	if err != nil || tree != a.Tree {
		return errors.New("implementation tree mismatch")
	}
	if _, err = worktreeCommand(ctx, repo, "merge-base", "--is-ancestor", a.Base, a.Commit); err != nil {
		return err
	}
	// A resolvable tree OID alone does not prove its blobs/history are local.
	// Lazy fetching is disabled by the shared Git command environment.
	_, err = worktreeCommand(ctx, repo, "rev-list", "--objects", "--missing=error", a.Commit)
	return err
}
