package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func observeExecutionWorkspace(ctx context.Context, run ExecutionRun, observed time.Time) ExecutionWorkspaceObservation {
	out, _ := observeExecutionWorkspaceDetails(ctx, run, observed)
	return out
}

func observeExecutionWorkspaceDetails(ctx context.Context, run ExecutionRun, observed time.Time) (ExecutionWorkspaceObservation, executionWorkspaceState) {
	out := executionWorkspaceIdentity(run, observed)
	w, category, err := readWorktreeReceiptObservation(ctx, run.workspace)
	if err != nil {
		return workspaceObservationFailure(out, category, err), executionWorkspaceState{}
	}
	return observeOwnedExecutionWorkspaceDetails(ctx, out, w)
}

// ObserveExecutionWorkspace performs the live owned-worktree read only for a
// Run selected by trusted composition. Project-wide history queries stay cheap.
func (s *Store) ObserveExecutionWorkspace(ctx context.Context, run ExecutionRun) ExecutionWorkspaceObservation {
	return observeExecutionWorkspace(ctx, run, time.Now().UTC())
}

func executionWorkspaceIdentity(run ExecutionRun, observed time.Time) ExecutionWorkspaceObservation {
	identity := sha256.Sum256(append([]byte(run.workspace+"\x00"), run.scopeDigest[:]...))
	return ExecutionWorkspaceObservation{Allocation: "allocation:" + formatDigest(identity), State: "owner_evidence_unavailable", Evidence: "studio-run:" + string(run.ID) + "/allocation", ObservedAt: observed}
}

func workspaceObservationFailure(out ExecutionWorkspaceObservation, category string, err error) ExecutionWorkspaceObservation {
	if category != "" {
		out.State = category
	}
	if err != nil {
		out.FailureDigest = sha256.Sum256([]byte(err.Error()))
	}
	return out
}

func observeOwnedExecutionWorkspace(ctx context.Context, out ExecutionWorkspaceObservation, w WorktreeReceipt) ExecutionWorkspaceObservation {
	out, _ = observeOwnedExecutionWorkspaceDetails(ctx, out, w)
	return out
}

func observeOwnedExecutionWorkspaceDetails(ctx context.Context, out ExecutionWorkspaceObservation, w WorktreeReceipt) (ExecutionWorkspaceObservation, executionWorkspaceState) {
	state, err := readExecutionWorkspaceState(ctx, w.Path)
	if err != nil {
		return workspaceObservationFailure(out, "git_read_failed", err), state
	}
	untrackedContent, contentComplete, err := hashUntrackedWorkspaceContent(w.Path, state.untracked)
	if err != nil {
		return workspaceObservationFailure(out, "content_read_failed", err), state
	}
	applyWorkspaceStatusCounts(&out, state.status)
	out.State, out.BaseCommit, out.HeadCommit, out.Tree = "observed_non_atomic", w.BaseCommit, state.head, state.tree
	out.ContentComplete = state.complete && contentComplete
	if !out.ContentComplete {
		out.State = "observed_bounded"
	}
	out.Dirty = len(state.status) != 0
	content := sha256.New()
	_, _ = content.Write([]byte(w.BaseCommit + "\x00" + state.head + "\x00" + state.tree + "\x00" + string(state.status) + "\x00"))
	_, _ = content.Write(state.diff)
	_, _ = content.Write(state.staged)
	_, _ = content.Write([]byte("\x00" + untrackedContent))
	copy(out.ContentDigest[:], content.Sum(nil))
	return out, state
}

type executionWorkspaceState struct {
	head, tree           string
	status, diff, staged []byte
	untracked            []byte
	complete             bool
}

func readExecutionWorkspaceState(ctx context.Context, path string) (executionWorkspaceState, error) {
	out := executionWorkspaceState{complete: true}
	var err error
	if out.head, err = worktreeCommand(ctx, path, "rev-parse", "--verify", "HEAD"); err != nil {
		return out, err
	}
	if out.tree, err = worktreeCommand(ctx, path, "rev-parse", "--verify", "HEAD^{tree}"); err != nil {
		return out, err
	}
	if out.status, out.complete, err = runWorkspaceObservationGit(ctx, path, "--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false", "status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignored=matching", "--ignore-submodules=none"); err != nil {
		return out, err
	}
	var complete bool
	if out.diff, complete, err = runWorkspaceObservationGit(ctx, path, "--no-optional-locks", "diff", "--binary", "--no-ext-diff", "--no-textconv"); err != nil {
		return out, err
	}
	out.complete = out.complete && complete
	if out.staged, complete, err = runWorkspaceObservationGit(ctx, path, "--no-optional-locks", "diff", "--cached", "--binary", "--no-ext-diff", "--no-textconv"); err != nil {
		return out, err
	}
	out.complete = out.complete && complete
	out.untracked, complete, err = runWorkspaceObservationGit(ctx, path, "--no-optional-locks", "ls-files", "--others", "--exclude-standard", "-z")
	if !complete {
		if end := bytes.LastIndexByte(out.untracked, 0); end >= 0 {
			out.untracked = out.untracked[:end+1]
		} else {
			out.untracked = nil
		}
	}
	out.complete = out.complete && complete
	return out, err
}

func runWorkspaceObservationGit(ctx context.Context, path string, args ...string) ([]byte, bool, error) {
	const maxOutput = 4 << 20
	return runWorktreeGitBounded(newWorktreeGitCommand(ctx, path, args...), maxOutput)
}

func hashUntrackedWorkspaceContent(root string, paths []byte) (string, bool, error) {
	if len(paths) == 0 {
		return "", true, nil
	}
	const maxFiles, maxBytes = 256, int64(4 << 20)
	digest := sha256.New()
	complete, files, copied := true, 0, int64(0)
	for path := range strings.SplitSeq(string(paths), "\x00") {
		if path == "" {
			continue
		}
		files++
		if files > maxFiles {
			complete = false
			continue
		}
		fileComplete, n, err := hashWorkspaceFile(digest, root, path, maxBytes-copied)
		if err != nil {
			return "", false, err
		}
		copied += n
		if !fileComplete {
			complete = false
		}
	}
	return hex.EncodeToString(digest.Sum(nil)), complete, nil
}

func hashWorkspaceFile(digest io.Writer, root, path string, remaining int64) (bool, int64, error) {
	name := filepath.Join(root, filepath.FromSlash(path))
	if !delegatedPath(root, name) {
		return false, 0, ErrConflict
	}
	info, err := os.Lstat(name)
	if err != nil {
		return false, 0, err
	}
	_, _ = digest.Write([]byte(path + "\x00" + info.Mode().String() + "\x00"))
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(name)
		if err == nil {
			_, _ = digest.Write([]byte(target))
		}
		return err == nil, 0, err
	}
	if !info.Mode().IsRegular() || remaining <= 0 {
		return false, 0, nil
	}
	file, err := os.Open(name)
	if err != nil {
		return false, 0, err
	}
	n, copyErr := io.CopyN(digest, file, min(info.Size(), remaining))
	closeErr := file.Close()
	if errors.Is(copyErr, io.EOF) {
		copyErr = nil
	}
	err = errors.Join(copyErr, closeErr)
	return n == info.Size(), n, err
}

func applyWorkspaceStatusCounts(out *ExecutionWorkspaceObservation, status []byte) {
	for entry := range strings.SplitSeq(string(status), "\x00") {
		if len(entry) < 2 {
			continue
		}
		switch entry[:2] {
		case "??":
			out.Untracked++
		case "!!":
			out.Ignored++
		default:
			out.TrackedChanges++
		}
	}
}

func formatDigest(digest [32]byte) string { return hex.EncodeToString(digest[:8]) }
