package studio

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflowPreservationRetainsStagedUntrackedAndReplay(t *testing.T) {
	w, lease, first, index := dirtyWorkflowPreservation(t)
	if got := worktreeGit(t, w.GitRepository, "show", first.Commit+":source.txt"); got != "unstaged" {
		t.Fatal(got)
	}
	if got := worktreeGit(t, w.GitRepository, "show", first.Commit+":new.txt"); got != "untracked" {
		t.Fatal(got)
	}
	if got := worktreeGit(t, w.GitRepository, "show", first.IndexCommit+":source.txt"); got != "staged" {
		t.Fatal(got)
	}
	if got := strings.TrimSpace(worktreeGit(t, w.Path, "rev-parse", "HEAD")); got != w.BaseCommit {
		t.Fatal("HEAD changed", got)
	}
	after, err := os.ReadFile(filepath.Join(w.GitDir, "index"))
	if err != nil || !bytes.Equal(index, after) {
		t.Fatal("original index changed", err)
	}
	slot := workflowPreservationSlot(w, "workflow", "context", "unit-one")
	if err = os.Remove(filepath.Join(slot, "receipt.json")); err != nil {
		t.Fatal(err)
	}
	replay, err := ReadWorkflowPreservation(t.Context(), w, "workflow", "context", "unit-one")
	if err != nil || replay != first {
		t.Fatal("pin-before-receipt replay", replay, first, err)
	}
	replay, err = PreserveWorkflowTree(t.Context(), w, "workflow", "context", "unit-one", w.BaseCommit, first.Tree, lease)
	if err != nil || replay != first {
		t.Fatal("command replay", replay, first, err)
	}
	second, err := PreserveWorkflowWork(t.Context(), w, "workflow", "context", "unit-two", lease)
	if err != nil || second.Commit != first.Commit {
		t.Fatal("unchanged staged/worktree state created another commit", second, err)
	}
}

func TestWorkflowPreservationIsolatesSiblingContextRefsAndReceiptSlots(t *testing.T) {
 w,lease,a,_ := dirtyWorkflowPreservation(t)
 if err := os.WriteFile(filepath.Join(w.Path,"sibling.txt"),[]byte("sibling work"),0600); err != nil { t.Fatal(err) }
 b,err := PreserveWorkflowWork(t.Context(),w,"workflow","sibling-context","unit-one",lease)
 if err != nil || a.Reference == b.Reference { t.Fatal("sibling reused private ref",a,b,err) }
 head := strings.TrimSpace(worktreeGit(t,w.GitRepository,"rev-parse",a.Reference))
 if head != a.Commit { t.Fatal("sibling overwrote A's pinned native receipt",head,a.Commit) }
 replay,err := ReadWorkflowPreservation(t.Context(),w,"workflow","context","unit-one")
 if err != nil || replay != a { t.Fatal("sibling overwrote original receipt slot",replay,err) }
 sibling,err := ReadWorkflowPreservation(t.Context(),w,"workflow","sibling-context","unit-one")
 if err != nil || sibling != b { t.Fatal("sibling receipt was not exact",sibling,err) }
}

func dirtyWorkflowPreservation(t *testing.T) (WorktreeReceipt, WorktreeLeasePort, WorkPreservation, []byte) {
	t.Helper()
	c, lease := worktreeFixture(t)
	w, err := AllocateWorktree(t.Context(), c, lease)
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(w.Path, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("source.txt", "staged")
	worktreeGit(t, w.Path, "add", "source.txt")
	write("source.txt", "unstaged")
	write("new.txt", "untracked")
	index, err := os.ReadFile(filepath.Join(w.GitDir, "index"))
	if err != nil {
		t.Fatal(err)
	}
	first, err := PreserveWorkflowWork(t.Context(), w, "workflow", "context", "unit-one", lease)
	if err != nil {
		t.Fatal(err)
	}
	return w, lease, first, index
}

func TestWorkflowPreservationRestoresMissingWorkspace(t *testing.T) {
	w, lease, _, _ := dirtyWorkflowPreservation(t)
	if err := RestoreWorkflowWorkspace(t.Context(), w, "workflow", "context", "unit-one", lease); err == nil {
		t.Fatal("restore overwrote existing directory")
	}
	if err := os.RemoveAll(w.Path); err != nil {
		t.Fatal(err)
	}
	if err := RestoreWorkflowWorkspace(t.Context(), w, "workflow", "context", "unit-one", lease); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"source.txt": "unstaged", "new.txt": "untracked"} {
		got, err := os.ReadFile(filepath.Join(w.Path, name))
		if err != nil || string(got) != want {
			t.Fatal("restored content", name, string(got), err)
		}
	}
	if got := worktreeGit(t, w.Path, "show", ":source.txt"); got != "staged" {
		t.Fatal("restored index", got)
	}
	if got := strings.TrimSpace(worktreeGit(t, w.Path, "rev-parse", "HEAD")); got != w.BaseCommit {
		t.Fatal("restored HEAD", got)
	}
}

func TestWorkflowRestorePreservesFilesAddedAfterInterruptedPreparation(t *testing.T) {
	w, lease, _, _ := dirtyWorkflowPreservation(t)
	if err := os.RemoveAll(w.Path); err != nil {
		t.Fatal(err)
	}
	slot := filepath.Join(workflowPreservationSlot(w, "workflow", "context", "unit-one"), "restore")
	if err := prepareWorkflowRestore(t.Context(), w, slot, lease); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(w.Path, "source.txt")
	if err := os.WriteFile(path, []byte("user edit"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RestoreWorkflowWorkspace(t.Context(), w, "workflow", "context", "unit-one", lease); err == nil {
		t.Fatal("interrupted restore overwrote new content")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "user edit" {
		t.Fatal(string(got), err)
	}
}

func TestWorkflowPreservationCleanReusesCommit(t *testing.T) {
	c, lease := worktreeFixture(t)
	w, err := AllocateWorktree(t.Context(), c, lease)
	if err != nil {
		t.Fatal(err)
	}
	first, err := PreserveWorkflowWork(t.Context(), w, "workflow", "context", "verification", lease)
	if err != nil || first.Commit != c.BaseCommit {
		t.Fatal(first, err)
	}
	second, err := PreserveWorkflowWork(t.Context(), w, "workflow", "context", "review", lease)
	if err != nil || second.Commit != first.Commit {
		t.Fatal(second, err)
	}
}
