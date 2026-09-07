package studio

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
)

func mergeCandidate(ctx context.Context, c CandidateCommand, r WorktreeReceipt, implementation ImplementationArtifact) (CandidateArtifact, error) {
	a := CandidateArtifact{TargetRef: c.TargetRef, Head: c.Workspace.Base, Implementation: c.Implementation, StrategyRevision: c.StrategyRevision, Preparation: candidateProvenance(r)}
	var err error
	if err = rejectCandidateMergeConfig(ctx, r.Path); err != nil {
		return a, err
	}
	if err = rejectCandidateInfoAttributes(ctx, r.Path); err != nil {
		return a, err
	}
	a.GitVersion, err = worktreeCommand(ctx, r.Path, "version")
	if err != nil {
		return a, err
	}
	a.MergeBases, a.Kind, err = candidateAncestry(ctx, r.Path, a.Head, implementation.Commit)
	if err != nil {
		return a, err
	}
	switch a.Kind {
	case "no_op":
		a.Commit = a.Head
	case "fast_forward":
		a.Commit = implementation.Commit
	case "merge":
		a.Commit, err = createCandidateMerge(ctx, r.Path, a.Head, implementation.Commit)
		if err != nil {
			return a, err
		}
	}
	// Only the allocated private branch advances. Git materializes the exact tree;
	// no file copying, target checkout reset, merge hook, or automatic commit runs.
	if _, err = worktreeCommand(ctx, r.Path, "-c", "merge.autoStash=false", "merge", "--ff-only", "--no-edit", "--no-autostash", "--", a.Commit); err != nil {
		return a, err
	}
	if err = validateImplementationCheckout(ctx, r, a.Commit); err != nil {
		return a, err
	}
	a.Tree, err = worktreeCommand(ctx, r.Path, "rev-parse", "--verify", a.Commit+"^{tree}")
	return a, err
}

// Ambient merge configuration (including custom executable drivers) cannot silently
// change a named strategy revision. A future policy may explicitly snapshot it.
func rejectCandidateMergeConfig(ctx context.Context, repo string) error {
	cmd := newWorktreeGitCommand(ctx, repo, "config", "--get-regexp", "^merge\\.")
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect candidate merge configuration: %w: %s", err, out)
	}
	return errors.New("ambient merge configuration is not part of the supported candidate strategy")
}

func candidateAncestry(ctx context.Context, repo, head, commit string) ([]string, string, error) {
	out, err := worktreeCommand(ctx, repo, "merge-base", "--all", head, commit)
	if err != nil {
		return nil, "", err
	}
	bases := strings.Fields(out)
	sort.Strings(bases)
	kind := "merge"
	if len(bases) == 1 && bases[0] == commit {
		kind = "no_op"
	} else if len(bases) == 1 && bases[0] == head {
		kind = "fast_forward"
	}
	return bases, kind, nil
}

// Git has no switch disabling info/attributes while keeping tracked attributes.
// Resolve its path through Git (linked worktrees share common-dir info) and fail
// closed even for symlinks, empty files or unreadable entries. Never mutate it.
func rejectCandidateInfoAttributes(ctx context.Context, repo string) error {
	path, err := worktreeCommand(ctx, repo, "rev-parse", "--path-format=absolute", "--git-path", "info/attributes")
	if err != nil {
		return err
	}
	if _, err = os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return errors.New("candidate requires absent repository info/attributes")
	}
	return nil
}

func createCandidateMerge(ctx context.Context, repo, head, commit string) (string, error) {
	// Empty core.attributesFile disables configured and default user attributes;
	// GIT_ATTR_NOSYSTEM disables installation attributes. Tracked .gitattributes
	// still participate in Git semantics and are retained with H/C.
	merge := newWorktreeGitCommand(ctx, repo, "-c", "core.attributesFile=", "-c", "merge.renames=true", "-c", "merge.renameLimit=0", "-c", "merge.directoryRenames=conflict", "-c", "merge.renormalize=false", "merge-tree", "--write-tree", "-Xfind-renames=50%", "-Xno-renormalize", head, commit)
	merge.Env = append(merge.Env, "GIT_ATTR_NOSYSTEM=1")
	data, err := merge.CombinedOutput()
	out := strings.TrimSpace(string(data))
	if err != nil {
		// Conflict and operational error both fail closed. Typed source-linked
		// conflict/effect reconciliation belongs to the subsequent executor boundary.
		return "", fmt.Errorf("candidate merge-tree failed: %w: %s", err, out)
	}
	tree := strings.Fields(out)
	if len(tree) != 1 || !exactGitOID(tree[0]) {
		return "", errors.New("merge-tree did not produce one clean tree")
	}
	cmd := newWorktreeGitCommand(ctx, repo, "-c", "core.fsync=loose-object", "-c", "core.fsyncMethod=fsync", "commit-tree", tree[0], "-p", head, "-p", commit)
	cmd.Env = append(cmd.Env, "GIT_AUTHOR_NAME=Studio", "GIT_AUTHOR_EMAIL=studio@localhost", "GIT_COMMITTER_NAME=Studio", "GIT_COMMITTER_EMAIL=studio@localhost", "GIT_AUTHOR_DATE=@0 +0000", "GIT_COMMITTER_DATE=@0 +0000")
	cmd.Stdin = strings.NewReader("Studio integration candidate\n")
	data, err = cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("create candidate commit: %w: %s", err, data)
	}
	return strings.TrimSpace(string(data)), nil
}
