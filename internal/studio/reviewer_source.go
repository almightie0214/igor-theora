package studio

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// reviewerGit preserves literal bytes and fails rather than truncating evidence.
// No working-tree filters, external diff drivers, replacement objects or fetches.
func reviewerGit(ctx context.Context, repo string, args ...string) ([]byte, error) {
	cmd := newWorktreeGitCommand(ctx, repo, args...)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(pipe, MaxManifestBytes+1))
	if readErr != nil || len(data) > MaxManifestBytes {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, errors.New("review Git evidence incomplete or oversized")
	}
	if err = cmd.Wait(); err != nil {
		return nil, err
	}
	return data, nil
}

// Reviewer reads must never silently lose the tail with no authorized reopen Tool.
func reviewerToolSource(ctx context.Context, repo string, review *ReviewerPacket, c ToolCall) ([]byte, error) {
	var data []byte
	var err error
	if c.Tool == "workspace.diff" {
		args := []string{"diff", "--no-ext-diff", "--no-textconv", "--no-color", "--binary", "--full-index", "--no-renames", review.Head, review.Commit, "--"}
		if c.Path != "" {
			if err = validateWorkspacePath(repo, c.Path); err != nil {
				return nil, err
			}
			args = append(args, ":(literal)"+c.Path)
		}
		data, err = reviewerGit(ctx, repo, args...)
	} else {
		data, err = reviewerSource(ctx, repo, review.Tree, c.Path)
	}
	if err != nil {
		return nil, err
	}
	if c.Offset > len(data) {
		return nil, ErrConflict
	}
	if c.Limit == 0 {
		if len(data) > MaxToolOutputBytes {
			return nil, errors.New("bounded Offset/Limit required for large Reviewer source")
		}
		return data, nil
	}
	return data[c.Offset : c.Offset+min(c.Limit, len(data)-c.Offset)], nil
}

func reviewerSource(ctx context.Context, repo, tree, path string) ([]byte, error) {
	if err := validateWorkspacePath(repo, path); err != nil {
		return nil, err
	}
	// Literal pathspec prevents glob/magic expansion. Reject symlink and gitlink
	// modes rather than following candidate-controlled links into host/private data.
	entry, err := reviewerGit(ctx, repo, "ls-tree", "-z", tree, "--", ":(literal)"+path)
	if err != nil {
		return nil, err
	}
	metadata, name, ok := strings.Cut(string(entry), "\t")
	fields := strings.Fields(metadata)
	if !ok || name != path+"\x00" || len(fields) != 3 {
		return nil, errors.New("exact review source missing")
	}
	if (fields[0] != "100644" && fields[0] != "100755") || fields[1] != "blob" || !exactGitOID(fields[2]) {
		return nil, errors.New("review source must be a regular Git blob")
	}
	return reviewerGit(ctx, repo, "cat-file", "blob", fields[2])
}

func reviewerGate(c ReviewerCommand, a CandidateArtifact) (StructuralGateArtifact, error) {
	g, err := ReadStructuralGate(c.Gate)
	if err != nil {
		return g, err
	}
	if err = reviewerGateBinding(c, a, g); err != nil {
		return g, err
	}
	if err = structuralProcessComplete(g.Build); err != nil {
		return g, err
	}
	if g.Build.ExitCode != 0 || g.BinaryDigest == ([32]byte{}) {
		return g, ErrConflict
	}
	if err = structuralProcessComplete(g.Check); err != nil {
		return g, err
	}
	original := g
	if err = classifyStructuralGate(&g); err != nil {
		return g, err
	}
	if g.Outcome != original.Outcome || g.PolicyDigest != original.PolicyDigest || g.SoftWarnings != original.SoftWarnings {
		return g, ErrConflict
	}
	return g, nil
}

func reviewerGateBinding(c ReviewerCommand, a CandidateArtifact, g StructuralGateArtifact) error {
	if g.Candidate != c.Candidate || g.Command.Candidate != c.Candidate || g.Head != a.Head || g.Commit != a.Commit || g.Tree != a.Tree || g.Error != "" {
		return ErrConflict
	}
	return nil
}

func reviewerScratch(ctx context.Context, c ReviewerCommand, w WorktreeReceipt) error {
	scratch, err := physicalDirectory(c.Scratch)
	if err != nil || scratch != filepath.Clean(c.Scratch) {
		return errors.New("physical Reviewer scratch required")
	}
	common, err := gitPhysicalPath(ctx, c.Repository, "--git-common-dir")
	if err != nil {
		return err
	}
	repository, err := physicalDirectory(c.Repository)
	if err != nil {
		return err
	}
	candidate, err := physicalDirectory(w.Path)
	if err != nil {
		return err
	}
	if reviewerPathsOverlap(candidate, scratch) || reviewerPathsOverlap(common, scratch) {
		return errors.New("Reviewer scratch overlaps source or Git storage")
	}
	if reviewerPathsOverlap(repository, scratch) && !reservedRepositoryScratch(repository, scratch) {
		return errors.New("Reviewer scratch overlaps source or Git storage")
	}
	return reviewerScratchWorktrees(ctx, c.Repository, repository, w.Path, scratch)
}

func reviewerScratchWorktrees(ctx context.Context, source, repository, candidate, scratch string) error {
	// Scratch must also avoid sibling implementation/resolver worktrees.
	listing, err := reviewerGit(ctx, source, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return err
	}
	roots := []string{}
	for _, field := range strings.Split(string(listing), "\x00") {
		if root, ok := strings.CutPrefix(field, "worktree "); ok {
			roots = append(roots, root)
		}
	}
	for _, root := range roots {
		physical, err := physicalDirectory(root)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) && !reviewerPathsOverlap(root, scratch) {
				slog.WarnContext(ctx, "Reviewer found missing historical worktree", "path", root)
				continue
			}
			return err
		}
		if physical == repository && reservedRepositoryScratch(repository, scratch) && physical != filepath.Clean(candidate) {
			continue
		}
		if reviewerPathsOverlap(physical, scratch) {
			return errors.New("Reviewer scratch overlaps source or Git storage")
		}
	}
	return nil
}

func reviewerPathsOverlap(a, b string) bool {
	a, b = strings.ToLower(filepath.Clean(a)), strings.ToLower(filepath.Clean(b))
	return a == b || strings.HasPrefix(a, b+string(filepath.Separator)) || strings.HasPrefix(b, a+string(filepath.Separator))
}
