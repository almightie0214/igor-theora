package studio

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLongFlowContextPreservesCheckpointReplayAndAbsence(t *testing.T) {
	s, w, m, _, lease := submissionResultSourceFixture(t, nil)
	family := "review:" + flowPurposeWorkIdentity()
	first, err := s.AbsentImplementationSubmissionDigest(t.Context(), m, w, "workflow", family)
	if err != nil || first == ([32]byte{}) {
		t.Fatal("long family absence proof rejected", err)
	}
	preserved, err := PreserveWorkflowWork(t.Context(), w, "workflow", family, m.Admission.Origin.WorkExecution.RunID, lease)
	if err != nil || preserved.ContextKey != family {
		t.Fatal("long family checkpoint rejected or rewritten", preserved, err)
	}
	replay, err := ReadWorkflowPreservation(t.Context(), w, "workflow", family, preserved.Command)
	if err != nil || replay != preserved {
		t.Fatal("long family checkpoint replay changed", replay, err)
	}
	if _, err = s.AbsentImplementationSubmissionDigest(t.Context(), m, w, "workflow", family); !errors.Is(err, ErrGitOwnerUnknown) {
		t.Fatal("preserved family was incorrectly declared absent", err)
	}
	if _, err = os.Stat(workflowPreservationSlot(w, "workflow", family, preserved.Command)); err != nil {
		t.Fatal("hashed preservation slot missing", err)
	}
}

func TestLongFlowContextPreservedSourceKeepsAccountingAndRestore(t *testing.T) {
	s, command, lease := longContextPreservedSourceFixture(t)
	first, err := s.PreparePreservedSourceWorkspace(t.Context(), command, lease)
	if err != nil || first.Preservation.ContextKey != command.ContextKey {
		t.Fatal("long family restore changed owner context", err)
	}
	changed := filepath.Join(command.Worktree.Path, "after-restore.txt")
	if err = os.WriteFile(changed, []byte("current work"), 0600); err != nil {
		t.Fatal(err)
	}
	unavailable := WorktreeLeasePort{Validate: func(context.Context, WorktreeOrigin, string) error { return os.ErrPermission }}
	replay, err := s.PreparePreservedSourceWorkspace(t.Context(), command, unavailable)
	if err != nil || replay.Digest != first.Digest {
		t.Fatal("long family restore replay changed", err)
	}
	if raw, err := os.ReadFile(changed); err != nil || string(raw) != "current work" {
		t.Fatal("restore replay overwrote new work", err)
	}
	command.Command += "-forged"
	command.Binding.AccountingDigest[0] ^= 1
	if _, err = s.PreparePreservedSourceWorkspace(t.Context(), command, lease); err == nil {
		t.Fatal("long family bypassed accounting owner digest", err)
	}
}

func longContextPreservedSourceFixture(t *testing.T) (*Store, PreservedSourceWorkspaceCommand, WorktreeLeasePort) {
	t.Helper()
	s, source, seal := sealedNativeStudioFixture(t)
	admission := manifestFixture(t, s)
	q := admission.Origin.WorkExecution
	q.ContextKey = "review:" + flowPurposeWorkIdentity()
	account := seal.Accounts[0]
	link, err := s.LinkPreservedSourceAccounting(t.Context(), PreservedSourceAccountingCommand{Source: source.Source, Command: "long-family-link", Project: q.Project, Workflow: q.WorkflowRun, SourceWorkflow: account.Workflow, SealDigest: source.Digest}, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	q.PreservedSource = &PreservedSourceBinding{Source: source.Source, SourceWorkflow: account.Workflow, AccountingIdentity: account.Identity, WorkspaceExecution: seal.Workspaces[0].Execution, AccountingContext: q.ContextKey, SealDigest: source.Digest, AccountingDigest: link.Digest, ConnectionDigest: sha256.Sum256([]byte("authenticated fixture connection"))}
	setWorkIdentity(t, q, flowPurposeWorkIdentity())
	if _, err = CaptureWorkExecutionRequest(*q); err != nil {
		t.Fatal("long AccountingContext rejected at capture", err)
	}
	allocation, lease := worktreeFixture(t)
	allocation.Origin = WorktreeOrigin{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: q.WorkUnit, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	base, err := s.PreparePreservedSourceGitBase(t.Context(), PreservedSourceGitBaseCommand{Project: q.Project, Workflow: q.WorkflowRun, Command: "long-family-base", Binding: *q.PreservedSource, Worktree: allocation}, func(context.Context, []string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	allocation.BaseCommit = base.Head
	w, err := AllocateWorktree(t.Context(), allocation, lease)
	if err != nil {
		t.Fatal(err)
	}
	admission.Execution.Workspace = w.Path
	manifest, err := admitSessionFixture(s, t.Context(), admission)
	if err != nil || manifest.Admission.PreservedSource == nil || manifest.Admission.PreservedSource.BudgetIdentity != account.Identity {
		t.Fatal("long family lost original accounting binding", err)
	}
	return s, PreservedSourceWorkspaceCommand{Project: q.Project, Workflow: q.WorkflowRun, ContextKey: q.ContextKey, Command: "long-family-restore", Binding: *q.PreservedSource, Worktree: w}, lease
}
