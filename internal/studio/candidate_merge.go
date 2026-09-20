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

func mergeCandidate(ctx context.Context, c CandidateCommand, r WorktreeReceipt, implementation ImplementationArtifact, slot string, lease WorktreeLeasePort) (CandidateArtifact, error) {
	a := CandidateArtifact{IntegrationBranchRef: c.IntegrationBranchRef, Head: c.Workspace.BaseCommit, Implementation: c.Implementation, Strategy: c.Strategy, Preparation: candidateProvenance(r)}
	a.IntegrationGitTarget, a.SourceGitRepository = c.IntegrationGitTarget, c.Workspace.GitRepository
	identity, err := validateIntegrationSource(ctx, c.Workspace.GitRepository, c.IntegrationGitTarget)
	if err != nil {
		return a, err
	}
	a.SourceIdentity = identity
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
		a.Commit, err = createCandidateMerge(ctx, r, slot, a.Head, implementation.Commit, lease)
		if err != nil {
			return a, err
		}
	}
	// Only the allocated private branch advances. Git materializes the exact tree;
	// no file copying, target checkout reset, merge hook, or automatic commit runs.
	step := gitOwnerStep{Worktree: r, Slot: slot, Name: "prepare-materialize", Repository: r.Path, Args: []string{"-c", "merge.autoStash=false", "merge", "--ff-only", "--no-edit", "--no-autostash", "--", a.Commit}}
	if evidence, runErr := runGitOwnerStep(ctx, step, lease); runErr != nil {
		return a, &preparationGitError{evidence: evidence, cause: runErr}
	}
	if err = validateImplementationCheckout(ctx, r, a.Commit); err != nil {
		return a, err
	}
	a.Tree, err = worktreeCommand(ctx, r.Path, "rev-parse", "--verify", a.Commit+"^{tree}")
	return a, err
}

// Ambient merge configuration (including custom executable drivers) cannot silently
// change a named strategy. A future policy may explicitly snapshot it.
func rejectCandidateMergeConfig(ctx context.Context, repo string) error {
	cmd := newWorktreeGitCommand(ctx, repo, "config", "--get-regexp", "^merge\\.")
	out, err := runWorktreeGit(cmd)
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

func createCandidateMerge(ctx context.Context, r WorktreeReceipt, slot, head, commit string, lease WorktreeLeasePort) (string, error) {
	// Empty core.attributesFile disables configured and default user attributes;
	// GIT_ATTR_NOSYSTEM disables installation attributes. Tracked .gitattributes
	// still participate in Git semantics and are retained with H/C.
	step := gitOwnerStep{Worktree: r, Slot: slot, Name: "prepare-merge-tree", Repository: r.Path, Environment: []string{"GIT_ATTR_NOSYSTEM=1"}, Args: []string{"-c", "core.attributesFile=", "-c", "merge.renames=true", "-c", "merge.renameLimit=0", "-c", "merge.directoryRenames=conflict", "-c", "merge.renormalize=false", "merge-tree", "--write-tree", "-z", "-Xfind-renames=50%", "-Xno-renormalize", head, commit}}
	evidence, runErr := runGitOwnerStep(ctx, step, lease)
	evidence.Operation = "merge-tree"
	tree, err := parseCandidateMerge(evidence, runErr, ctx.Err() != nil)
	if err != nil {
		return "", err
	}
	step.Name, step.Args = "prepare-commit", []string{"-c", "core.fsync=loose-object", "-c", "core.fsyncMethod=fsync", "commit-tree", tree, "-p", head, "-p", commit, "-m", "Studio integration candidate"}
	step.Environment = []string{"GIT_AUTHOR_NAME=Studio", "GIT_AUTHOR_EMAIL=studio@localhost", "GIT_COMMITTER_NAME=Studio", "GIT_COMMITTER_EMAIL=studio@localhost", "GIT_AUTHOR_DATE=@0 +0000", "GIT_COMMITTER_DATE=@0 +0000"}
	evidence, err = runGitOwnerStep(ctx, step, lease)
	if err != nil {
		return "", &preparationGitError{evidence: evidence, cause: err}
	}
	return strings.TrimSpace(string(evidence.Stdout)), nil
}
