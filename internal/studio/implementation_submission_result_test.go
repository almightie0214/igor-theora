package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func sealedSubmissionResultFixture(t *testing.T) (*Store, WorktreeReceipt, ImplementationSubmission, LoopResult) {
	t.Helper()
	s, w, m, result, lease := submissionResultSourceFixture(t, nil)
	submission, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease)
	if err != nil {
		t.Fatal(err)
	}
	return s, w, submission, result
}

func submissionResultSourceFixture(t *testing.T, prepare func(*Store, RunManifest)) (*Store, WorktreeReceipt, RunManifest, LoopResult, WorktreeLeasePort) {
	return submissionResultSourceWithOutput(t, prepare, &LoopOutput{Contract: "implementation_result", Summary: "sealed source", SubmittedPaths: []string{}})
}

func submissionResultSourceWithOutput(t *testing.T, prepare func(*Store, RunManifest), output *LoopOutput) (*Store, WorktreeReceipt, RunManifest, LoopResult, WorktreeLeasePort) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "submission.sqlite"))
	c := manifestFixture(t, s)
	c.Crew = fixTestCrew(t, c.Crew, "implementer")
	q := c.Origin.WorkExecution
	wc, lease := worktreeFixture(t)
	wc.Origin = WorktreeOrigin{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: q.WorkUnit, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	w, err := AllocateWorktree(t.Context(), wc, lease)
	if err != nil {
		t.Fatal(err)
	}
	c.Execution.Workspace = w.Path
	m, err := admitSessionFixture(s, t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	result, _, err := s.beginLoop(t.Context(), LoopCommand{Run: m.ID, Lane: c.Lane})
	if err != nil {
		t.Fatal(err)
	}
	if prepare != nil {
		prepare(s, m)
	}
	result.Run, result.ManifestDigest, result.Outcome = m.ID, m.Digest, "submitted"
	result.Output = output
	if err = s.saveLoop(t.Context(), &result); err != nil {
		t.Fatal(err)
	}
	return s, w, m, result, lease
}

func TestImplementationSubmissionResultReadsSealedOwnerWithoutWorkspace(t *testing.T) {
	s, w, submission, terminal := sealedSubmissionResultFixture(t)
	if err := os.Rename(w.Path, w.Path+".offline"); err != nil {
		t.Fatal(err)
	}
	receiptBefore, resultBefore := snapshotSubmissionResult(t, s, submission)
	for range 2 {
		got, result, digest, found, err := s.ReadImplementationSubmissionResult(t.Context(), submission.WorkExecution)
		if err != nil || !found || got != submission || digest != sha256.Sum256(receiptBefore) || !reflect.DeepEqual(result, terminal) {
			t.Fatal("sealed result required a current checkout or changed its owner", got, result, found, err)
		}
	}
	receiptAfter, resultAfter := snapshotSubmissionResult(t, s, submission)
	if !bytes.Equal(receiptBefore, receiptAfter) || !bytes.Equal(resultBefore, resultAfter) {
		t.Fatal("observation rewrote the original receipt, terminal result or budget")
	}
	if _, _, _, found, err := s.ReadImplementationSubmissionResult(t.Context(), "unrelated-run"); err != nil || found {
		t.Fatal("unrelated source resolved to a sealed result", found, err)
	}
}

func snapshotSubmissionResult(t *testing.T, s *Store, submission ImplementationSubmission) (receipt, result []byte) {
	t.Helper()
	if err := s.db.QueryRow(`SELECT receipt FROM studio_implementation_submissions WHERE source_work_execution=?`, submission.WorkExecution).Scan(&receipt); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, submission.AgentRun).Scan(&result); err != nil {
		t.Fatal(err)
	}
	return receipt, result
}

func TestImplementationSubmissionResultRejectsCorruptBinding(t *testing.T) {
	s, _, submission, _ := sealedSubmissionResultFixture(t)
	for _, kind := range []string{"generation", "source", "manifest", "terminal"} {
		t.Run(kind, func(t *testing.T) {
			changed := submission
			switch kind {
			case "generation":
				changed.Generation[0] ^= 1
			case "source":
				changed.WorkExecution = "another-run"
			case "manifest":
				changed.ManifestDigest[0] ^= 1
			case "terminal":
				changed.SubmissionDigest[0] ^= 1
			}
			if kind != "generation" {
				changed.Generation = [32]byte{}
				raw, _ := json.Marshal(changed)
				changed.Generation = sha256.Sum256(raw)
			}
			raw, err := json.Marshal(changed)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.db.Exec(`UPDATE studio_implementation_submissions SET receipt=? WHERE source_work_execution=?`, raw, submission.WorkExecution); err != nil {
				t.Fatal(err)
			}
			if _, _, _, found, err := s.ReadImplementationSubmissionResult(t.Context(), submission.WorkExecution); found || !errors.Is(err, ErrConflict) {
				t.Fatal("corrupt sealed owner binding accepted", kind, found, err)
			}
		})
	}
}
