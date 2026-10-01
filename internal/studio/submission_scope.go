package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// ExcludedInventory acknowledges names/kinds of ignored entries, never their
// contents. No ignored path leaves this owner through a receipt or correction.
type ExcludedInventory struct {
	Count  int    `json:"count"`
	Digest string `json:"digest"`
}

type submissionScope struct {
	Paths    []string
	Digest   [32]byte
	Excluded ExcludedInventory
}

// This marker covers validation before any seal Git command or durable intent.
var ErrSubmissionNotStarted = errors.New("implementation submission effect not started")

func (s *Store) ValidateImplementationSubmissionScope(ctx context.Context, m RunManifest, w WorktreeReceipt, result LoopResult, workKind string, lease WorktreeLeasePort) error {
	_, terminal, err := s.validateImplementationSubmissionSource(ctx, m, w, result, workKind, lease)
	if err != nil {
		return err
	}
	_, err = validateSubmissionScope(ctx, w, terminal.Output)
	if err != nil {
		return errors.Join(ErrSubmissionNotStarted, err)
	}
	return nil
}

func (s *Store) validateWorkspaceSubmission(ctx context.Context, lane LaneRef, run AgentRunID, output *LoopOutput) error {
	if output.Stop != nil || (output.Contract != "implementation_result" && output.Contract != "revised_artifact") {
		return nil
	}
	m, err := s.Manifest(ctx, lane, run)
	if err != nil {
		return err
	}
	w, err := s.WorkSessionWorkspace(ctx, m)
	if err != nil {
		return err
	}
	_, err = validateSubmissionScope(ctx, w, output)
	return err
}

func validateSubmissionScope(ctx context.Context, w WorktreeReceipt, output *LoopOutput) (submissionScope, error) {
	var scope submissionScope
	if err := validateSubmissionIndex(ctx, w.Path, ""); err != nil {
		return scope, err
	}
	ignored, err := observeExcludedInventory(ctx, w.Path)
	if err != nil {
		return scope, err
	}
	scope.Excluded = ignored
	if output.SubmittedPaths == nil {
		return scope, invalidSubmission("$.submitted_paths", "an explicit array covering every tracked or nonignored untracked change (empty for no changes)", "submitted change paths are required; inspect normal private Git status and include required new source")
	}
	if len(output.SubmittedPaths) > 4096 {
		return scope, invalidSubmission("$.submitted_paths", "at most 4096 exact paths", "submission scope is oversized")
	}
	scope.Paths = slices.Clone(output.SubmittedPaths)
	slices.Sort(scope.Paths)
	if err := validateSelectedPaths(ctx, w.Path, scope.Paths); err != nil {
		return scope, err
	}
	dirty, err := submissionDirtyPaths(ctx, w.Path)
	if err != nil {
		return scope, err
	}
	for _, path := range dirty {
		if _, found := slices.BinarySearch(scope.Paths, path); !found {
			return scope, invalidSubmission("$.submitted_paths", "every tracked/nonignored dirty path explicitly selected", "a normal change is omitted; inspect private Git status and include all required source, additions and deletions")
		}
	}
	if output.ExcludedInventory == nil && ignored.Count != 0 || output.ExcludedInventory != nil && *output.ExcludedInventory != ignored {
		return scope, excludedInventoryCorrection(ignored)
	}
	raw, _ := json.Marshal(scope.Paths)
	scope.Digest = sha256.Sum256(raw)
	return scope, nil
}

func validateSelectedPaths(ctx context.Context, repo string, paths []string) error {
	seen := make(map[string]bool)
	for _, path := range paths {
		key := strings.ToLower(path)
		if seen[key] {
			return invalidSubmission("$.submitted_paths", "unique exact paths", "duplicate or aliased path")
		}
		seen[key] = true
		if err := validateSubmissionPath(repo, path); err != nil {
			return err
		}
		if err := validateSelectedSource(ctx, repo, path); err != nil {
			return err
		}
	}
	return nil
}

func excludedInventoryCorrection(inventory ExcludedInventory) error {
	return invalidSubmission("$.excluded_inventory", fmt.Sprintf("{\"count\":%d,\"digest\":%q}", inventory.Count, inventory.Digest), "acknowledge this current excluded inventory after normal private Git inspection (git status --ignored and git check-ignore); required ignored source must be made nonignored through workspace ignore/source rules, never force-added; ignored names and bytes must stay private")
}

// Scope Git output is private. Bound it and discard diagnostics rather than
// publishing Git's ignored-path warnings through the shared diagnostic logger.
func submissionGit(ctx context.Context, repo, index string, input io.Reader, args ...string) (string, error) {
	cmd := newWorktreeGitCommand(ctx, repo, args...)
	if index != "" {
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
	}
	cmd.Stdin, cmd.Stderr = input, io.Discard
	out := boundedGitOutput{limit: MaxManifestBytes}
	cmd.Stdout = &out
	err := cmd.Run()
	var exit *exec.ExitError
	if args[0] == "check-ignore" && errors.As(err, &exit) && exit.ExitCode() == 1 {
		err = nil
	}
	if err != nil || out.truncated {
		return "", errors.New("private submission Git inspection failed or exceeded its bound")
	}
	return strings.TrimSuffix(string(out.data), "\n"), nil
}

func observeExcludedInventory(ctx context.Context, repo string) (ExcludedInventory, error) {
	raw, err := submissionGit(ctx, repo, "", nil, "ls-files", "--others", "--ignored", "--exclude-standard", "-z")
	if err != nil {
		return ExcludedInventory{}, err
	}
	paths := nulPaths(raw)
	if len(paths) == 0 {
		return ExcludedInventory{}, nil
	}
	slices.Sort(paths)
	hash := sha256.New()
	for _, path := range paths {
		// Lstat cannot follow a final symlink. Do not read ignored bytes.
		mode, err := excludedInventoryKind(os.Lstat(filepath.Join(repo, filepath.FromSlash(path))))
		if err != nil {
			return ExcludedInventory{}, err
		}
		_, _ = io.WriteString(hash, path+"\x00"+mode+"\x00")
	}
	return ExcludedInventory{Count: len(paths), Digest: hex.EncodeToString(hash.Sum(nil))}, nil
}

func excludedInventoryKind(info os.FileInfo, err error) (string, error) {
	if errors.Is(err, os.ErrNotExist) {
		return "absent", nil
	}
	if err != nil {
		return "", errors.New("private excluded inventory inspection failed")
	}
	return info.Mode().Type().String(), nil
}

func nulPaths(raw string) []string {
	if raw == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(raw, "\x00"), "\x00")
}

func validateSubmissionIndex(ctx context.Context, repo, index string) error {
	entries, err := submissionGit(ctx, repo, index, nil, "ls-files", "-v", "-z")
	if err != nil {
		return err
	}
	for _, entry := range nulPaths(entries) {
		if !strings.HasPrefix(entry, "H ") {
			return invalidSubmission("$.submitted_paths", "ordinary merged index without hidden flags", "inspect and correct private index flags/conflicts before resubmitting")
		}
	}
	staged, err := submissionGit(ctx, repo, index, nil, "ls-files", "--stage", "-z")
	if err != nil {
		return err
	}
	for _, entry := range nulPaths(staged) {
		if !strings.HasPrefix(entry, "100644 ") && !strings.HasPrefix(entry, "100755 ") {
			return invalidSubmission("$.submitted_paths", "regular source blobs without symlinks or submodules", "privately inspect and correct unsupported source/index modes before resubmitting")
		}
	}
	added, err := submissionGit(ctx, repo, index, nil, "diff", "--cached", "--name-only", "--diff-filter=A", "--no-renames", "-z", "HEAD", "--")
	if err != nil || added == "" {
		return err
	}
	ignored, err := submissionGit(ctx, repo, index, strings.NewReader(added), "check-ignore", "--no-index", "--stdin", "-z")
	if err != nil {
		return err
	}
	if ignored != "" {
		return invalidSubmission("$.submitted_paths", "no new ignored entries in the existing index", "privately inspect and unstage force-added ignored entries; correct workspace ignore/source rules for required source before resubmitting")
	}
	return nil
}

func submissionDirtyPaths(ctx context.Context, repo string) ([]string, error) {
	var paths []string
	for _, args := range [][]string{{"diff", "--name-only", "--no-renames", "-z", "HEAD", "--"}, {"diff", "--cached", "--name-only", "--no-renames", "-z", "HEAD", "--"}, {"ls-files", "--others", "--exclude-standard", "-z"}} {
		raw, err := submissionGit(ctx, repo, "", nil, args...)
		if err != nil {
			return nil, err
		}
		paths = append(paths, nulPaths(raw)...)
	}
	slices.Sort(paths)
	return slices.Compact(paths), nil
}

func validateSelectedSource(ctx context.Context, repo, path string) error {
	entry, err := submissionGit(ctx, repo, "", nil, "ls-tree", "-z", "HEAD", "--", ":(literal)"+path)
	if err != nil {
		return err
	}
	if entry != "" {
		if !strings.HasPrefix(entry, "100644 ") && !strings.HasPrefix(entry, "100755 ") {
			return invalidSubmission("$.submitted_paths", "regular source files", "symlinks, directories and submodules cannot be submitted")
		}
		info, err := os.Lstat(filepath.Join(repo, filepath.FromSlash(path)))
		if !errors.Is(err, os.ErrNotExist) && (err != nil || !info.Mode().IsRegular()) {
			return invalidSubmission("$.submitted_paths", "regular tracked source or deletion", "tracked source was replaced by an unsupported file type")
		}
		return nil
	}
	ignored, err := submissionGit(ctx, repo, "", strings.NewReader(path+"\x00"), "check-ignore", "--no-index", "--stdin", "-z")
	if err != nil {
		return err
	}
	if ignored != "" {
		return invalidSubmission("$.submitted_paths", "required source made nonignored before submission", "correct the workspace ignore/source rules after private Git inspection; do not force-add or disclose ignored source paths")
	}
	info, err := os.Lstat(filepath.Join(repo, filepath.FromSlash(path)))
	if err != nil || !info.Mode().IsRegular() {
		return invalidSubmission("$.submitted_paths", "an existing regular source file or tracked deletion", "selected source does not exist as a regular file")
	}
	return nil
}

func validateSubmissionPath(root, path string) error {
	bad := func() error {
		return invalidSubmission("$.submitted_paths", "exact repository-relative paths without traversal, Git boundaries, Windows aliases or symlinks", "untrusted or aliased submission path; use private Git's exact source names")
	}
	if validateWorkspacePath(root, path) != nil || strings.ContainsAny(path, "\x00\r\n*?[]<>|\"") {
		return bad()
	}
	current := root
	for _, part := range strings.Split(path, "/") {
		if submissionWindowsAlias(part) {
			return bad()
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return bad()
		}
	}
	return nil
}

func submissionWindowsAlias(part string) bool {
	base := strings.ToUpper(strings.SplitN(part, ".", 2)[0])
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if strings.Contains(part, "~") {
		return true
	}
	return len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9'
}
