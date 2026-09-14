package studio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCandidateConflictEvidence(t *testing.T) {
	c, port, implementation := candidateFixture(t, "conflict")
	ref, err := PrepareCandidate(context.Background(), c, port)
	var failure *PreparationFailure
	if ref != (CandidateReference{}) || !errors.As(err, &failure) || failure.Evidence.Kind != "integration_conflict" {
		t.Fatalf("conflict must return typed evidence, not a candidate: %v", err)
	}
	e := failure.Evidence
	assertConflictEvidence(t, c, implementation, e)
	saved, err := ReadPreparationFailure(context.Background(), c)
	if err != nil || !reflect.DeepEqual(e, saved) {
		t.Fatal("failure evidence not durable", err)
	}
	assertCandidateFailureRefs(t, c.Workspace.GitRepository, c.Workspace.BaseCommit)
	for _, path := range []string{e.Workspace.Path, implementation.Worktree.Path, c.Workspace.GitRepository} {
		worktreeGit(t, path, "reset", "--hard", implementation.Worktree.BaseCommit)
	}
	worktreeGit(t, c.Workspace.GitRepository, "reflog", "expire", "--expire=now", "--all")
	worktreeGit(t, c.Workspace.GitRepository, "gc", "--prune=now")
	saved, err = ReadPreparationFailureReference(context.Background(), c.Workspace.GitRepository, failure.Reference)
	if err != nil || !reflect.DeepEqual(e, saved) {
		t.Fatal("evidence lost after GC", err)
	}
	for _, entry := range saved.Conflicts {
		worktreeGit(t, c.Workspace.GitRepository, "cat-file", "blob", entry.Object)
	}
}

func assertConflictEvidence(t *testing.T, c CandidateCommand, implementation ImplementationCommand, e PreparationFailureEvidence) {
	t.Helper()
	if e.Head != c.Workspace.BaseCommit || e.ImplementationCommit != implementation.Commit || e.Preparation.RunID != c.Workspace.Origin.RunID || len(e.Conflicts) != 3 || e.Effect != "quarantined" || e.Git.ExitCode != 1 {
		t.Fatalf("missing source/effect evidence: %+v", e)
	}
	for _, entry := range e.Conflicts {
		if string(entry.Path) != "source.txt" || entry.Stage < 1 || entry.Stage > 3 || !exactGitOID(entry.Object) {
			t.Fatalf("invalid conflict entry: %+v", entry)
		}
	}
}

func TestCandidateOperationalFailureEvidenceAndNoReplay(t *testing.T) {
	c, port, _ := candidateFixture(t, "fast-forward")
	r, err := AllocateWorktree(context.Background(), c.Workspace, port)
	if err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(r.GitDir, "index.lock")
	if err = os.WriteFile(lock, []byte("foreign lock"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = PrepareCandidate(context.Background(), c, port)
	var failure *PreparationFailure
	if !errors.As(err, &failure) || failure.Evidence.Kind != "operational_failure" || failure.Evidence.Git.ExitCode == 0 || len(failure.Evidence.Git.Stderr) == 0 {
		t.Fatalf("Git failure misclassified or diagnostics lost: %v", err)
	}
	if err = os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	_, err = PrepareCandidate(context.Background(), c, port)
	if err == nil || !strings.Contains(err.Error(), "reconciliation required") {
		t.Fatal("unsettled workspace replayed", err)
	}
	assertCandidateFailureRefs(t, c.Workspace.GitRepository, c.Workspace.BaseCommit)
}

func TestCandidateFailureReceiptTamperAndCrashRemainQuarantined(t *testing.T) {
	c, port, _ := candidateFixture(t, "conflict")
	_, err := PrepareCandidate(context.Background(), c, port)
	var failure *PreparationFailure
	if !errors.As(err, &failure) {
		t.Fatal(err)
	}
	slot := filepath.Join(filepath.Dir(failure.Evidence.Workspace.Path), "candidate")
	// A success receipt must never override an already recorded failure.
	if err = writeCandidateRecord(filepath.Join(slot, "receipt.json"), CandidateReference{}); err != nil {
		t.Fatal(err)
	}
	if _, err = PrepareCandidate(context.Background(), c, port); err == nil {
		t.Fatal("failure reused as success")
	}
	if err = os.WriteFile(filepath.Join(slot, "failure.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadPreparationFailure(context.Background(), c); err == nil {
		t.Fatal("partial failure receipt accepted")
	}
	if _, err = PrepareCandidate(context.Background(), c, port); err == nil {
		t.Fatal("partial failure replayed")
	}
	bad := failure.Reference
	bad.Digest[0] ^= 1
	if _, err = ReadPreparationFailureReference(context.Background(), c.Workspace.GitRepository, bad); err == nil {
		t.Fatal("wrong digest accepted")
	}
	worktreeGit(t, c.Workspace.GitRepository, "symbolic-ref", preparationFailureRef(failure.Reference), c.IntegrationBranchRef)
	if _, err = ReadPreparationFailureReference(context.Background(), c.Workspace.GitRepository, failure.Reference); err == nil {
		t.Fatal("symbolic failure pin accepted")
	}
}

func TestCandidateConflictParserFailsClosed(t *testing.T) {
	oid := strings.Repeat("a", 40)
	path := "space\tline\n" + string([]byte{255})
	out := []byte(oid + "\x00100644 " + oid + " 2\t" + path + "\x00\x001\x00" + path + "\x00CONFLICT (contents)\x00diagnostic\x00")
	base := PreparationGitEvidence{Stdout: out, ExitCode: 1, Started: true, Completed: true}
	for _, kind := range []string{"conflict", "exit-128", "cancelled", "truncated", "no-process", "clean-exit"} {
		t.Run(kind, func(t *testing.T) {
			e := base
			switch kind {
			case "exit-128":
				e.ExitCode = 128
			case "truncated":
				e.Stdout = out[:len(out)-1]
			case "no-process":
				e.Started = false
			case "clean-exit":
				e.ExitCode = 0
			}
			_, err := parseCandidateMerge(e, errors.New("fixture exit"), kind == "cancelled")
			var failure *preparationGitError
			if !errors.As(err, &failure) {
				t.Fatal("missing failure", err)
			}
			if (failure.conflictTree != "") != (kind == "conflict") {
				t.Fatal("wrong conflict classification", kind)
			}
			if kind == "conflict" && string(failure.conflicts[0].Path) != path {
				t.Fatal("path bytes changed")
			}
		})
	}
}
