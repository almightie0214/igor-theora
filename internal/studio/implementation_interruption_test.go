package studio

import (
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestImplementationSubmissionAfterConsumedLocalInterruption(t *testing.T) {
	for _, kind := range []string{"file", "process"} {
		t.Run(kind, func(t *testing.T) {
			s, w, m, result, lease := submissionResultSourceWithOutput(t, func(s *Store, m RunManifest) {
				installSubmissionInterruption(t, s, m, kind, true, true)
			}, &LoopOutput{Contract: "implementation_result", Summary: "preserved partial work", SubmittedPaths: []string{"partial.txt"}})
			submission, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease)
			if err != nil {
				t.Fatal("recovered workspace could not seal", err)
			}
			if _, err := CommitImplementation(t.Context(), w, submission, lease); err != nil {
				t.Fatal("local artifact could not commit", err)
			}
			assertInterruptedSubmissionOriginals(t, s, w, m, submission)
		})
	}
}

func TestImplementationSubmissionKeepsUnconfirmedWriterFence(t *testing.T) {
	for _, tc := range []struct {
		name            string
		ended, consumed bool
	}{{"unconfirmed-writer", false, true}, {"unconsumed-interruption", true, false}} {
		t.Run(tc.name, func(t *testing.T) {
			s, w, m, result, lease := submissionResultSourceWithOutput(t, func(s *Store, m RunManifest) {
				installSubmissionInterruption(t, s, m, "file", tc.ended, tc.consumed)
			}, &LoopOutput{Contract: "implementation_result", Summary: "preserved partial work", SubmittedPaths: []string{"partial.txt"}})
			if _, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease); err == nil {
				t.Fatal("unconfirmed/unconsumed effect permitted sealing")
			}
		})
	}
}

func installSubmissionInterruption(t *testing.T, s *Store, m RunManifest, kind string, ended, consumed bool) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(m.Admission.Execution.Workspace, "partial.txt"), []byte("preserved work"), 0600); err != nil {
		t.Fatal(err)
	}
	c := ToolCall{Lane: m.Admission.Lane, Run: m.ID, Invocation: "inv", ID: "partial", Tool: "workspace.write", Path: "partial.txt", Content: []byte("preserved work")}
	if kind == "process" {
		c.Tool, c.Executable = "process.run", "fixture"
		request, _ := json.Marshal(processRequest{Lane: c.Lane, Run: c.Run, Invocation: c.Invocation, Call: c.ID, Executable: c.Executable})
		receipt, _ := json.Marshal(processReceipt{Run: c.Run, Invocation: c.Invocation, Call: c.ID, RequestDigest: sha256.Sum256(request), Status: ToolEffectUnknown, Activated: true, Exited: ended, DescendantsCleared: ended})
		if _, err := s.db.Exec(`INSERT INTO studio_process_calls VALUES(?,?,?)`, c.Run, c.ID, receipt); err != nil {
			t.Fatal(err)
		}
	} else {
		request, _ := json.Marshal(c)
		digest := sha256.Sum256(request)
		receipt, _ := json.Marshal(ToolResult{Run: c.Run, Invocation: c.Invocation, Call: c.ID, Status: ToolEffectUnknown, WriterEnded: ended})
		if _, err := s.db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt) VALUES(?,?,?,?)`, c.Run, c.ID, digest[:], receipt); err != nil {
			t.Fatal(err)
		}
	}
	if consumed {
		if _, err := s.consumeInterruptedTool(t.Context(), c, "response"); err != nil {
			t.Fatal(err)
		}
	}
}

func assertInterruptedSubmissionOriginals(t *testing.T, s *Store, w WorktreeReceipt, m RunManifest, submission ImplementationSubmission) {
	t.Helper()
	reopened, err := OpenStore(t.Context(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, found, err := reopened.ReadImplementationSubmissionResult(t.Context(), submission.WorkExecution); err != nil || !found {
		t.Fatal("sealed owner did not survive reopen", found, err)
	}
	if _, _, found, err := reopened.ReplayImplementationSubmission(t.Context(), m, w); err != nil || !found {
		t.Fatal("sealed owner replay failed", found, err)
	}
	effects, err := reopened.ToolEffects(t.Context(), m.Admission.Lane, m.ID, "", 10)
	if err != nil || len(effects) != 1 || effects[0].Status != ToolEffectUnknown {
		t.Fatal("local sealing rewrote original uncertainty", effects, err)
	}
	if data, err := os.ReadFile(filepath.Join(w.Path, "partial.txt")); err != nil || string(data) != "preserved work" {
		t.Fatal("partial workspace was replaced", string(data), err)
	}
}
