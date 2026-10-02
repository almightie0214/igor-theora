package studio

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func submissionScopeFixture(t *testing.T) (WorktreeReceipt, WorktreeLeasePort, *LoopOutput) {
	t.Helper()
	command, lease := worktreeFixture(t)
	w, err := AllocateWorktree(t.Context(), command, lease)
	if err != nil {
		t.Fatal(err)
	}
	candidateWrite(t, w.Path, ".gitignore", "private-cache/\n")
	if err := os.MkdirAll(filepath.Join(w.Path, "private-cache"), 0700); err != nil {
		t.Fatal(err)
	}
	candidateWrite(t, w.Path, "private-cache/secret.log", "PRIVATE_IGNORED_BYTES")
	candidateWrite(t, w.Path, "required.go", "package required\n")
	return w, lease, &LoopOutput{Contract: "implementation_result", Summary: "implemented", SubmittedPaths: []string{".gitignore", "required.go"}}
}

func scopeIssueText(t *testing.T, err error) string {
	t.Helper()
	var validation *submissionValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("expected correctable scope issue: %v", err)
	}
	raw, _ := json.Marshal(validation.Issues)
	if strings.Contains(string(raw), "secret.log") || strings.Contains(string(raw), "PRIVATE_IGNORED_BYTES") {
		t.Fatal("ignored material escaped owner")
	}
	return string(raw)
}

func TestSubmissionScopeAcknowledgmentAndRequiredSource(t *testing.T) {
	w, _, output := submissionScopeFixture(t)
	_, err := validateSubmissionScope(t.Context(), w, output)
	if text := scopeIssueText(t, err); !strings.Contains(text, "excluded_inventory") || !strings.Contains(text, "private Git inspection") {
		t.Fatal(text)
	}
	ack, err := observeExcludedInventory(t.Context(), w.Path)
	if err != nil || ack.Count != 1 || len(ack.Digest) != 64 {
		t.Fatal(ack, err)
	}
	output.ExcludedInventory = &ack
	if _, err := validateSubmissionScope(t.Context(), w, output); err != nil {
		t.Fatal(err)
	}
	output.SubmittedPaths = []string{".gitignore"}
	_, err = validateSubmissionScope(t.Context(), w, output)
	if !strings.Contains(scopeIssueText(t, err), "omitted") {
		t.Fatal(err)
	}
	output.SubmittedPaths = []string{".gitignore", "required.go", "private-cache/secret.log"}
	_, err = validateSubmissionScope(t.Context(), w, output)
	if !strings.Contains(scopeIssueText(t, err), "workspace ignore/source rules") {
		t.Fatal(err)
	}
	output.SubmittedPaths = []string{".gitignore", "required.go"}
	candidateWrite(t, w.Path, "private-cache/another.log", "also private")
	_, err = validateSubmissionScope(t.Context(), w, output)
	if !strings.Contains(scopeIssueText(t, err), "excluded_inventory") {
		t.Fatal(err)
	}
}

func TestSubmissionScopeRejectsUnsafePathsAndHiddenIndex(t *testing.T) {
	w, _, output := submissionScopeFixture(t)
	ack, _ := observeExcludedInventory(t.Context(), w.Path)
	output.ExcludedInventory = &ack
	for _, path := range []string{"../escape", "/absolute", "C:/absolute", "source.txt:stream", ":(glob)*", ".GIT/config", ".git./config", "GIT~1/config", "con.txt", "source.txt.", "a\\b", "a\x00b"} {
		t.Run(path, func(t *testing.T) {
			output.SubmittedPaths = []string{".gitignore", "required.go", path}
			_, err := validateSubmissionScope(t.Context(), w, output)
			scopeIssueText(t, err)
		})
	}
	output.SubmittedPaths = []string{".gitignore", "required.go"}
	worktreeGit(t, w.Path, "update-index", "--assume-unchanged", "source.txt")
	_, err := validateSubmissionScope(t.Context(), w, output)
	if !strings.Contains(scopeIssueText(t, err), "index flags") {
		t.Fatal(err)
	}
}

func TestSubmissionScopeRejectsIgnoredIndexOnlyBlob(t *testing.T) {
	w, _, output := submissionScopeFixture(t)
	worktreeGit(t, w.Path, "add", "-f", "--", "private-cache/secret.log")
	if err := os.Remove(filepath.Join(w.Path, "private-cache/secret.log")); err != nil {
		t.Fatal(err)
	}
	_, err := validateSubmissionScope(t.Context(), w, output)
	if !strings.Contains(scopeIssueText(t, err), "force-added ignored") {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(worktreeGit(t, w.Path, "rev-parse", "HEAD")); got != w.BaseCommit {
		t.Fatal("scope inspection changed HEAD")
	}
}

func TestSubmissionScopeRejectsSymlinkAncestors(t *testing.T) {
	w, _, output := submissionScopeFixture(t)
	if err := os.Symlink(candidateTempDir(t), filepath.Join(w.Path, "escape")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	output.SubmittedPaths = []string{".gitignore", "required.go", "escape/new.go"}
	_, err := validateSubmissionScope(t.Context(), w, output)
	scopeIssueText(t, err)
}

func TestSubmissionScopeCommitCaptureReplayPreservesExcludedInventory(t *testing.T) {
	w, lease, output := submissionScopeFixture(t)
	ack, _ := observeExcludedInventory(t.Context(), w.Path)
	output.ExcludedInventory = &ack
	scope, err := validateSubmissionScope(t.Context(), w, output)
	if err != nil {
		t.Fatal(err)
	}
	head, tree, err := buildImplementationTree(t.Context(), w, lease, scope.Paths)
	if err != nil {
		t.Fatal(err)
	}
	submission := ImplementationSubmission{WorkExecution: w.Origin.RunID, WorkspaceOwner: w.Owner, SourceHead: head, ProspectiveTree: tree, SubmittedPathsDigest: scope.Digest, SubmittedPathCount: len(scope.Paths), ExcludedInventory: ack}
	commit, err := CommitImplementation(t.Context(), w, submission, lease)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateImplementationCheckout(t.Context(), w, commit); err == nil {
		t.Fatal("polluted source passed strict candidate checkout validation")
	}
	command := ImplementationCommand{Worktree: w, Commit: commit, SourceAgentRun: "agent-run", Finalization: ImplementationFinalization{WorkUnit: "finalize", RunID: "finalize-run", Epoch: 1}, ExcludedInventory: ack}
	ref, err := CaptureImplementation(t.Context(), command, lease)
	if err != nil {
		t.Fatal(err)
	}
	assertPrivateScopedArtifact(t, w, ref, tree)
	assertCommitReceiptRecovery(t, w, submission, lease, commit)
	if replay, err := CaptureImplementation(t.Context(), command, lease); err != nil || replay != ref {
		t.Fatal("capture replay", replay, err)
	}
	if got, err := os.ReadFile(filepath.Join(w.Path, "private-cache/secret.log")); err != nil || string(got) != "PRIVATE_IGNORED_BYTES" {
		t.Fatal("excluded bytes changed", err)
	}
}

func assertPrivateScopedArtifact(t *testing.T, w WorktreeReceipt, ref ImplementationReference, tree string) {
	t.Helper()
	artifact, err := ReadImplementation(t.Context(), w.GitRepository, ref)
	if err != nil || artifact.Tree != tree {
		t.Fatal(artifact, err)
	}
	raw, _ := json.Marshal(artifact)
	if strings.Contains(string(raw), "private-cache") || strings.Contains(string(raw), "PRIVATE_IGNORED_BYTES") {
		t.Fatal("artifact disclosed ignored material")
	}
	if paths := worktreeGit(t, w.Path, "ls-tree", "-r", "--name-only", tree); strings.Contains(paths, "private-cache") || !strings.Contains(paths, "required.go") {
		t.Fatal("wrong submitted tree", paths)
	}
}

func TestSubmissionScopeSealRevalidatesBeforeAnyEffect(t *testing.T) {
	output := &LoopOutput{Contract: "implementation_result", Summary: "missing explicit scope"}
	s, w, m, result, lease := submissionResultSourceWithOutput(t, nil, output)
	if _, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease); !errors.Is(err, ErrSubmissionNotStarted) {
		t.Fatal("pre-effect rejection was not classified", err)
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_implementation_submissions`).Scan(&count); err != nil || count != 0 {
		t.Fatal("invalid output sealed", count, err)
	}
}

func TestCheckpointTreePreservesNormalWorkWithIgnoredInventory(t *testing.T) {
	command, lease := worktreeFixture(t)
	w, err := AllocateWorktree(t.Context(), command, lease)
	if err != nil {
		t.Fatal(err)
	}
	candidateWrite(t, w.Path, ".gitignore", "private-cache/\n")
	if err := os.MkdirAll(filepath.Join(w.Path, "private-cache"), 0700); err != nil {
		t.Fatal(err)
	}
	candidateWrite(t, w.Path, "private-cache/secret.log", "private bytes")
	candidateWrite(t, w.Path, "required.go", "package required\n")
	_, tree, err := prospectiveImplementationTree(t.Context(), w, lease)
	if err != nil {
		t.Fatal("ignored inventory blocked normal checkpoint snapshot", err)
	}
	files := worktreeGit(t, w.Path, "ls-tree", "-r", "--name-only", tree)
	if !strings.Contains(files, ".gitignore\n") || !strings.Contains(files, "required.go\n") || strings.Contains(files, "private-cache") {
		t.Fatal("normal source was omitted or excluded bytes entered snapshot", files)
	}
	if content, err := os.ReadFile(filepath.Join(w.Path, "private-cache/secret.log")); err != nil || string(content) != "private bytes" {
		t.Fatal("excluded material changed", err)
	}
}

func TestCheckpointRejectsForceStagedIgnoredIndexBeforeRetention(t *testing.T) {
	w, lease, _ := submissionScopeFixture(t)
	candidateWrite(t, w.Path, "private-cache/other.log", "excluded cache")
	worktreeGit(t, w.Path, "add", "-f", "--", "private-cache/secret.log")
	before := worktreeGit(t, w.Path, "write-tree")
	if _, err := PreserveWorkflowWork(t.Context(), w, "workflow", "context", "private-index", lease); err == nil {
		t.Fatal("ignored staged bytes were retained by checkpoint")
	}
	if _, err := os.Lstat(workflowPreservationSlot(w, "workflow", "context", "private-index")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("rejected index created a preservation slot", err)
	}
	if after := worktreeGit(t, w.Path, "write-tree"); before != after {
		t.Fatal("checkpoint rejection changed original index")
	}
	if refs := worktreeGit(t, w.GitRepository, "for-each-ref", "--format=%(refname)", "refs/theora/checkpoints/"); refs != "" {
		t.Fatal("private index gained checkpoint reachability", refs)
	}
	if content, err := os.ReadFile(filepath.Join(w.Path, "private-cache/secret.log")); err != nil || string(content) != "PRIVATE_IGNORED_BYTES" {
		t.Fatal("rejected ignored material changed", err)
	}
}
