package studio

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// This is an owner-level Git regression, not a substitute for the project
// admission/reopen fixture. Its submission models the trusted owner input.
func commitClassificationFixture(t *testing.T) (WorktreeReceipt, ImplementationSubmission, string) {
	t.Helper()
	command, lease := worktreeFixture(t)
	w, err := AllocateWorktree(t.Context(), command, lease)
	if err != nil {
		t.Fatal(err)
	}
	submission := ImplementationSubmission{WorkExecution: w.Origin.RunID, WorkspaceOwner: w.Owner,
		SourceHead: w.BaseCommit, ProspectiveTree: strings.TrimSpace(worktreeGit(t, w.Path, "rev-parse", "HEAD^{tree}"))}
	slot, err := prepareImplementationCommit(t.Context(), w, submission, lease)
	if err != nil {
		t.Fatal(err)
	}
	return w, submission, slot
}

func commitClassificationCommit(t *testing.T, w WorktreeReceipt, subject string) {
	t.Helper()
	worktreeGit(t, w.Path, "-c", "user.name=fixture", "-c", "user.email=fixture@localhost",
		"-c", "core.hooksPath=", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "--no-verify", "-qm", subject)
}

func TestImplementationCommitMismatchIsOwnerConflict(t *testing.T) {
	for _, kind := range []string{"parent", "tree", "subject", "dirty", "hidden_index"} {
		t.Run(kind, func(t *testing.T) {
			w, submission, slot := commitClassificationFixture(t)
			changeCommitClassificationEvidence(t, w, kind)
			if err := validateOwnedWorktree(t.Context(), w); err != nil {
				t.Fatal("mismatch must retain authentic allocation and base ancestry", err)
			}
			before := commitClassificationEvidence(t, w, slot)
			for range 2 {
				observed, err := ObserveImplementationCommit(t.Context(), w, submission)
				if !errors.Is(err, ErrConflict) || observed.Commit != "" || observed.EffectsSettled || observed.Digest != ([32]byte{}) {
					t.Fatal("semantic mismatch was not an owner-local refusal", observed, err)
				}
			}
			if after := commitClassificationEvidence(t, w, slot); !reflect.DeepEqual(before, after) {
				t.Fatal("owner observation changed checkout, index, refs or original intent")
			}
		})
	}
}

func changeCommitClassificationEvidence(t *testing.T, w WorktreeReceipt, kind string) {
	t.Helper()
	subject := "Implementation " + w.Origin.RunID
	switch kind {
	case "parent":
		commitClassificationCommit(t, w, "unrelated intermediate commit")
	case "tree":
		if err := os.WriteFile(filepath.Join(w.Path, "source.txt"), []byte("different tree\n"), 0600); err != nil {
			t.Fatal(err)
		}
		worktreeGit(t, w.Path, "add", "source.txt")
	case "subject":
		subject = "unrelated descendant"
	}
	commitClassificationCommit(t, w, subject)
	if kind == "hidden_index" {
		worktreeGit(t, w.Path, "update-index", "--assume-unchanged", "source.txt")
	}
	if kind == "dirty" || kind == "hidden_index" {
		if err := os.WriteFile(filepath.Join(w.Path, "source.txt"), []byte("preserve uncommitted bytes\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func commitClassificationEvidence(t *testing.T, w WorktreeReceipt, slot string) map[string]string {
	t.Helper()
	out := map[string]string{"refs": worktreeGit(t, w.GitRepository, "for-each-ref", "--format=%(refname) %(objectname)")}
	for _, path := range []string{filepath.Join(slot, "intent.json"), filepath.Join(w.Path, "source.txt"),
		filepath.Join(w.GitDir, "index"), filepath.Join(w.GitDir, "HEAD"), filepath.Join(w.GitDir, "locked")} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		out[path] = string(raw)
	}
	entries, err := os.ReadDir(slot)
	if err != nil || len(entries) != 1 || entries[0].Name() != "intent.json" {
		t.Fatal("observation wrote a receipt or dispatched native owner work", entries, err)
	}
	return out
}

func TestImplementationCommitExactShapeDoesNotInventSettlement(t *testing.T) {
	w, submission, slot := commitClassificationFixture(t)
	commitClassificationCommit(t, w, "Implementation "+w.Origin.RunID)
	before := commitClassificationEvidence(t, w, slot)
	observed, err := ObserveImplementationCommit(t.Context(), w, submission)
	if err != nil || observed.Commit == "" || observed.EffectsSettled || observed.Digest != ([32]byte{}) {
		t.Fatal("matching Git shape is not native child settlement or a receipt", observed, err)
	}
	if !reflect.DeepEqual(before, commitClassificationEvidence(t, w, slot)) {
		t.Fatal("matching observation mutated its original evidence")
	}
	if err := validateImplementationCheckout(t.Context(), w, submission.SourceHead); !errors.Is(err, ErrConflict) {
		t.Fatal("changed HEAD did not retain a typed owner conflict", err)
	}
}

func TestImplementationCommitReadFailuresRemainInfrastructureErrors(t *testing.T) {
	w, submission, _ := commitClassificationFixture(t)
	commitClassificationCommit(t, w, "Implementation "+w.Origin.RunID)
	head := strings.TrimSpace(worktreeGit(t, w.Path, "rev-parse", "HEAD"))
	for _, kind := range []string{"cancelled", "deadline", "missing_object"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			commit := head
			var want error
			switch kind {
			case "cancelled":
				cancel()
				want = context.Canceled
			case "deadline":
				var deadlineCancel context.CancelFunc
				ctx, deadlineCancel = context.WithDeadline(ctx, time.Unix(0, 1))
				defer deadlineCancel()
				want = context.DeadlineExceeded
			case "missing_object":
				commit = strings.Repeat("0", len(head))
			}
			err := validateCommittedSubmission(ctx, w, submission, commit)
			if err == nil || errors.Is(err, ErrConflict) || errors.Is(err, ErrGitOwnerUnknown) {
				t.Fatal("infrastructure failure was reclassified as an owner wait", err)
			}
			var exit *exec.ExitError
			if want != nil && !errors.Is(err, want) || want == nil && !errors.As(err, &exit) {
				t.Fatal("original context or native Git error was lost", err)
			}
		})
	}
}

func TestImplementationCheckoutStatFailureIsNotConflict(t *testing.T) {
	w, submission, _ := commitClassificationFixture(t)
	commitClassificationCommit(t, w, "Implementation "+w.Origin.RunID)
	head := strings.TrimSpace(worktreeGit(t, w.Path, "rev-parse", "HEAD"))
	// An invalid native pathname yields a real Stat error on both supported
	// hosts. It is not evidence that an alternate object store exists.
	w.CommonDir = filepath.Join(w.CommonDir, "invalid\x00path")
	err := validateCommittedSubmission(t.Context(), w, submission, head)
	var pathError *os.PathError
	if !errors.As(err, &pathError) || errors.Is(err, ErrConflict) {
		t.Fatal("filesystem failure was hidden as a semantic conflict", err)
	}
}
