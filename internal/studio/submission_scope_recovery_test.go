package studio

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSubmissionScopeRecoveryUsesOriginalExcludedInventory(t *testing.T) {
	output := &LoopOutput{Contract: "implementation_result", Summary: "normal source with private remainder", SubmittedPaths: []string{".gitignore", "required.go"}}
	s, w, m, result, lease := submissionResultSourceWithOutput(t, func(_ *Store, m RunManifest) {
		root := m.Admission.Execution.Workspace
		candidateWrite(t, root, ".gitignore", "private/\n")
		if err := os.Mkdir(filepath.Join(root, "private"), 0700); err != nil {
			t.Fatal(err)
		}
		candidateWrite(t, root, "private/ignored.log", "private bytes")
		candidateWrite(t, root, "required.go", "package required\n")
		ack, err := observeExcludedInventory(t.Context(), root)
		if err != nil {
			t.Fatal(err)
		}
		output.ExcludedInventory = &ack
	}, output)
	submission, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease)
	if err != nil {
		t.Fatal(err)
	}
	finalization := ImplementationFinalization{WorkUnit: "finalize", RunID: "finalize-run", Epoch: 1}
	if _, err := s.BeginImplementationFinalization(t.Context(), submission, finalization); err != nil {
		t.Fatal(err)
	}
	commit, err := CommitImplementation(t.Context(), w, submission, lease)
	if err != nil {
		t.Fatal(err)
	}
	command := ImplementationCommand{Worktree: w, Commit: commit, SourceAgentRun: m.ID, Finalization: finalization, ExcludedInventory: submission.ExcludedInventory}
	ref, err := CaptureImplementation(t.Context(), command, lease)
	if err != nil {
		t.Fatal(err)
	}
	recovery := ImplementationRecoveryCommand{Worktree: w, Submission: submission, Finalization: finalization}
	observed, err := s.ObserveImplementationRecovery(t.Context(), recovery)
	if err != nil || observed.Reference != ref || observed.Remaining != "finalization_receipt" {
		t.Fatal("recovery discarded original ignored binding", observed, err)
	}
	completed, err := s.CompleteImplementationRecovery(t.Context(), recovery, lease)
	if err != nil || completed.Reference != ref || completed.FinalizationRun != finalization.RunID {
		t.Fatal("recovery recaptured instead of completing original receipt", completed, err)
	}
}
