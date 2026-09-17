package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func validateImplementationCheckout(ctx context.Context, r WorktreeReceipt, commit string) error {
	head, err := worktreeCommand(ctx, r.Path, "rev-parse", "--verify", "HEAD")
	if err != nil || head != commit {
		return errors.New("implementation commit is not the owned HEAD")
	}
	shallow, err := worktreeCommand(ctx, r.Path, "rev-parse", "--is-shallow-repository")
	if err != nil || shallow != "false" {
		return errors.New("implementation requires complete local Git history")
	}
	if _, err = os.Stat(filepath.Join(r.CommonDir, "objects", "info", "alternates")); !errors.Is(err, os.ErrNotExist) {
		return errors.New("implementation cannot retain externally owned alternate objects")
	}
	// Hidden index flags can make status report clean while tracked bytes differ.
	entries, err := worktreeCommand(ctx, r.Path, "ls-files", "-v", "-z")
	if err != nil {
		return err
	}
	for _, entry := range strings.Split(entries, "\x00") {
		if entry != "" && !strings.HasPrefix(entry, "H ") {
			return errors.New("implementation has hidden or unmerged index entries")
		}
	}
	status, err := worktreeCommand(ctx, r.Path, "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false", "status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignored=matching", "--ignore-submodules=none")
	if err != nil {
		return err
	}
	if status != "" {
		return errors.New("implementation has uncaptured staged, dirty, untracked or ignored changes")
	}
	return rejectImplementationGitlinks(ctx, r.Path, commit)
}

func rejectImplementationGitlinks(ctx context.Context, repo, commit string) error {
	entries, err := worktreeCommand(ctx, repo, "ls-tree", "-r", "-z", commit)
	if err != nil {
		return err
	}
	for _, entry := range strings.Split(entries, "\x00") {
		if strings.HasPrefix(entry, "160000 ") {
			return errors.New("implementation submodule objects require separate retention")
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

func retainImplementation(ctx context.Context, repo string, a ImplementationArtifact) (ImplementationReference, error) {
	raw, err := json.Marshal(a)
	if err != nil {
		return ImplementationReference{}, err
	}
	ref := ImplementationReference{Digest: sha256.Sum256(raw)}
	// Git owns object/ref atomicity and fsync ordering; no ad-hoc copy or DB
	// transaction can substitute for a reachability root understood by Git GC.
	cmd := newWorktreeGitCommand(ctx, repo, "-c", "core.fsync=loose-object,reference", "-c", "core.fsyncMethod=fsync", "mktag")
	cmd.Stdin = strings.NewReader(implementationTag(a, raw) + "\n")
	out, err := runWorktreeGit(cmd)
	if err != nil {
		return ImplementationReference{}, fmt.Errorf("retain implementation tag: %w: %s", err, out)
	}
	ref.Object = strings.TrimSpace(string(out))
	if !exactGitOID(ref.Object) {
		return ImplementationReference{}, errors.New("invalid retained tag object")
	}
	if err = rejectSymbolicImplementationPin(ctx, repo, ref); err != nil {
		return ImplementationReference{}, err
	}
	_, pinErr := worktreeCommand(ctx, repo, "-c", "core.fsync=loose-object,reference", "-c", "core.fsyncMethod=fsync", "update-ref", "--no-deref", implementationRef(ref), ref.Object, strings.Repeat("0", len(ref.Object)))
	if _, err = ReadImplementation(ctx, repo, ref); err != nil {
		return ImplementationReference{}, errors.Join(pinErr, err)
	}
	return ref, nil
}

func validateImplementationArtifact(ctx context.Context, repo string, a ImplementationArtifact, tag string) error {
	if !exactGitOID(a.Commit) || !exactGitOID(a.Tree) || !exactGitOID(a.Base) || a.Provenance.Epoch <= 0 || a.Provenance.FinalizationEpoch <= 0 {
		return errors.New("invalid implementation identity")
	}
	p := a.Provenance
	for _, value := range []string{p.Project, p.Goal, p.Task, p.Node, p.RunID, p.WorktreeOwner, string(p.SourceAgentRun), p.FinalizationNode, p.FinalizationRunID} {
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
