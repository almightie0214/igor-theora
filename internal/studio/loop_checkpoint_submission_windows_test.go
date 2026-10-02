package studio

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func checkpointFixerFixture(t *testing.T) *checkpointRecoveryFixture {
	t.Helper()
	s, fix, _, _ := fixFixture(t, "isolated_fixer")
	assignment := fix.Request.Material.Inputs["assignment"]
	var assigned FixAssignmentMaterial
	if err := json.Unmarshal(assignment.Payload, &assigned); err != nil {
		t.Fatal(err)
	}
	assigned.Mode = "isolated_fixer"
	assignment.Payload, _ = json.Marshal(assigned)
	assignment.Digest = sha256.Sum256(assignment.Payload)
	fix.Request.Material.Inputs["assignment"] = assignment
	observedAccount(t, s, "checkpoint-fixer")
	if _, err := s.PublishRotation(t.Context(), PolicyCaller{"admin", true}, RotationCommand{Command: "fix-policy", Provider: "openai", Mode: RotationSequential}); err != nil {
		t.Fatal(err)
	}
	var material map[string]any
	if err := json.Unmarshal([]byte(fix.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	material["Route"] = admittedRoute{Provider: "openai", Model: "observed-alias", Protocol: CodexProtocol, Effort: "high", Tier: "priority", RequiredCapabilities: []Capability{Text, NativeTools}}
	material["Tools"] = []string{"workspace.read"}
	role := material["Role"].(map[string]any)
	role["Output"], role["RequiredCapabilities"] = "implementation_result", []string{"text", "tool_call"}
	raw, _ := json.Marshal(material)
	var err error
	fix.Crew, err = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	fix.Execution.Workspace = checkpointFixerWorkspace(t, fix.Request)
	m, err := s.AdmitFix(t.Context(), fix)
	if err != nil {
		t.Fatal(err)
	}
	f := &checkpointRecoveryFixture{store: s}
	f.command = LoopCommand{Lane: m.Admission.Lane, Run: m.ID, Progress: ProgressPolicy{Revision: "fix-recovery", WindowSteps: 10}}
	f.claim = recoveryClaimFixture(t, s, &f.command, &f.port)
	f.executor = NewCodexExecutor(s)
	return f
}

func checkpointFixerWorkspace(t *testing.T, q WorkExecutionRequest) string {
	t.Helper()
	c, lease := worktreeFixture(t)
	c.Origin = WorktreeOrigin{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: q.WorkUnit, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	w, err := AllocateWorktree(t.Context(), c, lease)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(w.Path, "x"), []byte("preserved fixer Tool output"), 0600); err != nil {
		t.Fatal(err)
	}
	return w.Path
}

func TestLoopCheckpointPreservesFixerSubmissionRejection(t *testing.T) {
	f := checkpointFixerFixture(t)
	var resumedBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.sends++
		switch f.sends {
		case 1:
			fmt.Fprint(w, codecStream())
		case 2:
			fmt.Fprint(w, roleFinalStream(`{"contract":"implementation_result","summary":"finding omitted","submitted_paths":["x"]}`))
		default:
			resumedBody, _ = io.ReadAll(r.Body)
			fmt.Fprint(w, roleFinalStream(`{"contract":"implementation_result","summary":"finding corrected","submitted_paths":["x"],"dispositions":[{"finding":"f","status":"applied","evidence":"x.go fixed and regression passed"}]}`))
		}
	}))
	t.Cleanup(server.Close)
	f.executor.transport.endpoint = server.URL
	if _, err := f.store.db.Exec(`CREATE TRIGGER interrupt_fixer_checkpoint BEFORE UPDATE ON studio_loops WHEN NEW.phase='consume' AND NEW.checkpoint LIKE '%/2' BEGIN SELECT RAISE(ABORT,'interrupt after rejected Fixer checkpoint'); END`); err != nil {
		t.Fatal(err)
	}
	r, err := NewAgentExecutor(f.store, f.port).ExecuteCodex(t.Context(), f.command, f.executor)
	if !errors.Is(err, ErrRunWaiting) || f.sends != 2 || r.Progress.Step != 2 {
		t.Fatal("rejected Fixer checkpoint interruption", f.sends, r.Progress.Step, r.Outcome, err)
	}
	dispatch := string(f.command.Run) + "-inv-2-http"
	original := checkpointFixerRejection(t, f, dispatch)
	if _, err := f.store.db.Exec(`DROP TRIGGER interrupt_fixer_checkpoint`); err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	r, err = NewAgentExecutor(f.store, f.port).ExecuteCodex(t.Context(), f.command, f.executor)
	if err != nil || r.Outcome != "completed" || f.sends != 3 || r.Output == nil || r.Output.Summary != "finding corrected" {
		t.Fatalf("rejected checkpoint finalized instead of correcting: sends=%d outcome=%s output=%+v err=%v", f.sends, r.Outcome, r.Output, err)
	}
	assertCheckpointJournalCounts(t, f, 3, 1)
	assertFixerCorrectionInRequest(t, resumedBody, original.Content[len(original.Content)-1])
	if replay := checkpointFixerRejection(t, f, dispatch); !reflect.DeepEqual(replay.Content, original.Content) {
		t.Fatal("durable Fixer rejection changed on reopen")
	}
}

func checkpointFixerRejection(t *testing.T, f *checkpointRecoveryFixture, dispatch string) InvocationTurn {
	t.Helper()
	var raw []byte
	if err := f.store.db.QueryRow(`SELECT evidence FROM studio_http_responses WHERE dispatch=? AND kind='submission_processing'`, dispatch).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var rejection SubmissionProcessingResult
	if err := json.Unmarshal(raw, &rejection); err != nil || rejection.Code != SubmissionCodeFindingCoverage {
		t.Fatal("fixture did not reject finding coverage", rejection.Code, err)
	}
	evidence, err := f.store.DispatchEvidence(t.Context(), f.command.Lane, f.command.Run, dispatch)
	if err != nil {
		t.Fatal(err)
	}
	inspection, err := inspectNativeTurn(evidence.Invocation.Request, evidence.Invocation.Events)
	if err != nil || inspection.Output == nil || inspection.Submission != nil {
		t.Fatal("fixture rejection was a structural decode error", err)
	}
	turn := InvocationTurn{Content: evidence.Invocation.Result.Content}
	appendSubmissionCorrection(&turn, dispatch, rejection)
	return turn
}

func assertFixerCorrectionInRequest(t *testing.T, body []byte, correction InvocationContent) {
	t.Helper()
	var request struct {
		Input []struct {
			Content []struct{ Text string }
		}
	}
	if err := json.Unmarshal(body, &request); err != nil {
		t.Fatal(err)
	}
	for _, item := range request.Input {
		for _, content := range item.Content {
			if content.Text == correction.Text && strings.Contains(content.Text, SubmissionCodeFindingCoverage) {
				return
			}
		}
	}
	t.Fatal("next model request omitted the exact durable Fixer correction")
}
