package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

func processFixture(t *testing.T) (*Store, processRequest) {
	return processFixtureWithTools(t, []string{"process.run"})
}

func processFixtureWithTools(t *testing.T, tools []string) (*Store, processRequest) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "process.sqlite"))
	c := manifestFixture(t, s)
	c.Execution.Workspace = t.TempDir()
	c.Execution.Scratch = c.Execution.Workspace
	c.Execution.Profile = "trusted-local-" + runtime.GOOS
	c.Execution.Platform = runtime.GOOS + "/" + runtime.GOARCH
	var crew map[string]any
	_ = json.Unmarshal([]byte(c.Crew.content), &crew)
	crew["Tools"] = tools
	data, _ := json.Marshal(crew)
	c.Crew, _ = CaptureCrewMaterial(data, sha256.Sum256(data))
	a, err := approveProcessFixture(s, context.Background(), ApprovalCommand{Project: c.Lane.Room.Project, Command: "approve", Approver: "operator", PolicyRevision: "policy-1", Profile: c.Execution.Profile, Platform: c.Execution.Platform, ScopeDigest: c.Execution.ScopeDigest, ApprovedAt: time.Now().Add(-time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	c.Execution.ApprovalID = a.ID
	m, err := admitSessionFixture(s, context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	return s, processRequest{Lane: c.Lane, Run: m.ID, Invocation: "inv", Call: "call", Executable: exe, Args: []string{"-test.run=^TestProcessChild$", "--", "studio-child"}}
}

func TestProcessReceiptReplayIgnoresPathChange(t *testing.T) {
	s, c := processFixture(t)
	ctx := withWorkspaceObservation(context.Background())
	call := ToolCall{Lane: c.Lane, Run: c.Run, Invocation: c.Invocation, ID: c.Call, Tool: "process.run", Executable: c.Executable, Args: c.Args}
	authority := &ToolEffectAuthority{Current: func(context.Context, ProcessApproval) error { return nil }}
	result, err := s.dispatchTool(ctx, call, authority)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	again, err := s.dispatchTool(ctx, call, authority)
	if err != nil || again.Digest != result.Digest || again.Status != result.Status {
		t.Fatalf("path change replayed effect: %+v %v", again, err)
	}
}

func TestProcessChild(t *testing.T) {
	if len(os.Args) < 2 || os.Args[len(os.Args)-1] != "studio-child" {
		return
	}
	if os.Getenv("STUDIO_SECRET_CANARY") != "" {
		os.Exit(9)
	}
	wd, _ := os.Getwd()
	_, _ = os.Stdout.WriteString(wd + "\n")
	_, _ = os.Stderr.WriteString("child-stderr")
	os.Exit(0)
}

func TestProcessIdentity(t *testing.T) {
	t.Setenv("STUDIO_SECRET_CANARY", "must-not-inherit")
	s, c := processFixture(t)
	check := func(context.Context, ProcessApproval) error { return nil }
	r, err := s.spawnProcess(context.Background(), c, check)
	if err != nil {
		t.Fatal(err)
	}
	want := ToolEffectUnknown // Linux process groups cannot exclude escaped descendants.
	if runtime.GOOS == "windows" {
		want = ToolSucceeded
	}
	if r.PID == 0 || !r.Exited || r.ExitCode != 0 || r.Status != want || len(r.Stdout) == 0 || string(r.Stderr) != "child-stderr" || r.Dispatch == "" || r.StdinID == r.StdoutID {
		t.Fatalf("receipt: %+v", r)
	}
	s.Shutdown()
	s, err = OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.spawnProcess(context.Background(), c, check)
	if err != nil || !reflect.DeepEqual(again, r) {
		t.Fatalf("duplicate: %+v %v", again, err)
	}
}

func TestProcessSpawnFailure(t *testing.T) {
	s, c := processFixture(t)
	check := func(context.Context, ProcessApproval) error { return nil }
	c.Call = "missing"
	c.Executable = filepath.Join(t.TempDir(), "invalid.exe")
	if err := os.WriteFile(c.Executable, []byte("not an executable"), 0700); err != nil {
		t.Fatal(err)
	}
	failed, err := s.spawnProcess(context.Background(), c, check)
	if err != nil || failed.Status != ToolFailed || failed.PID != 0 || failed.Dispatch == "" {
		t.Fatalf("spawn failure: %+v %v", failed, err)
	}
}

func TestProcessApprovalFence(t *testing.T) {
	s, c := processFixture(t)
	if _, err := s.spawnProcess(context.Background(), c, nil); err == nil {
		t.Fatal("missing current authority accepted")
	}
	m, err := s.Manifest(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	if err = revokeProcessFixture(s, context.Background(), c.Lane.Room.Project, m.Admission.Approval.ID, "revoke", "operator"); err != nil {
		t.Fatal(err)
	}
	_, err = s.spawnProcess(context.Background(), c, func(context.Context, ProcessApproval) error { return nil })
	if got := classifyToolError(err); got == nil || got.Code != ToolCodeCapabilityUnavailable {
		t.Fatal("revoked approval was not classified as unavailable", err)
	}
	var intents int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_process_calls WHERE run_id=?`, c.Run).Scan(&intents); err != nil || intents != 0 {
		t.Fatal("revoked approval created a process intent", intents, err)
	}
}

func TestProcessCrewDenialIsCorrectable(t *testing.T) {
	s, c := processFixtureWithTools(t, nil)
	call := ToolCall{Lane: c.Lane, Run: c.Run, Invocation: c.Invocation, ID: c.Call, Tool: "process.run", Executable: c.Executable, Args: c.Args}
	err := s.preflightProcessTool(t.Context(), call, &ToolEffectAuthority{Current: func(context.Context, ProcessApproval) error { return nil }})
	if got := classifyToolError(err); got == nil || got.Code != ToolCodePermissionDenied || !got.Code.Correctable() {
		t.Fatal("Crew denial did not remain correctable", got)
	}
	var intents int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_process_calls WHERE run_id=?`, c.Run).Scan(&intents); err != nil || intents != 0 {
		t.Fatal("Crew denial created a process intent", intents, err)
	}
}

func TestProcessAdmissionRecheckReturnsRepairWait(t *testing.T) {
	s, c := processFixture(t)
	m, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	checks := 0
	check := func(context.Context, ProcessApproval) error {
		checks++
		if checks == 1 {
			return revokeProcessFixture(s, t.Context(), c.Lane.Room.Project, m.Admission.Approval.ID, "revoke-after-intent", "operator")
		}
		return nil
	}
	r, err := s.spawnProcess(t.Context(), c, check)
	if got := classifyToolError(err); got == nil || got.Code != ToolCodeCapabilityUnavailable || got.Code.Correctable() {
		t.Fatal("admission recheck did not request configuration repair", got)
	}
	if checks != 1 || r.Status != ToolFailed || r.Activated {
		t.Fatal("process entered effect after failed admission recheck", checks, r)
	}
	saved, err := s.nativeToolReceipt(t.Context(), c.Run, ToolCall{ID: c.Call, Tool: "process.run"})
	if err != nil || saved.Status != ToolFailed {
		t.Fatal("confirmed no-effect receipt was not durable", saved, err)
	}
}

func TestProcessIntentPersistFailureIsProcessingWait(t *testing.T) {
	s, c := processFixture(t)
	if _, err := s.db.Exec(`CREATE TRIGGER fail_process_intent BEFORE INSERT ON studio_process_calls BEGIN SELECT RAISE(ABORT,'intent persist failed'); END`); err != nil {
		t.Fatal(err)
	}
	r, err := s.spawnProcess(t.Context(), c, func(context.Context, ProcessApproval) error { return nil })
	if got := classifyToolError(err); got == nil || got.Code != ToolCodeProcessingUncommitted {
		t.Fatal("process intent persistence failure was misclassified", got)
	}
	if r.Activated || r.PID != 0 {
		t.Fatal("process dispatched without a durable intent", r)
	}
	var intents int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_process_calls WHERE run_id=?`, c.Run).Scan(&intents); err != nil || intents != 0 {
		t.Fatal("failed process intent was retained", intents, err)
	}
}

func TestProcessReceiptPersistFailurePreservesUnknownIntent(t *testing.T) {
	s, c := processFixture(t)
	if _, err := s.db.Exec(`CREATE TRIGGER fail_process_receipt BEFORE UPDATE OF receipt ON studio_process_calls BEGIN SELECT RAISE(ABORT,'receipt persist failed'); END`); err != nil {
		t.Fatal(err)
	}
	first, err := s.spawnProcess(t.Context(), c, func(context.Context, ProcessApproval) error { return nil })
	if got := classifyToolError(err); got == nil || got.Code != ToolCodeProcessingUncommitted {
		t.Fatal("process receipt persistence failure was misclassified", got)
	}
	assertAttemptedProcessUnknown(t, first)
	saved := readProcessReceipt(t, s, c)
	assertDurableProcessIntentUnknown(t, saved, first.Dispatch)
	again, err := s.spawnProcess(t.Context(), c, func(context.Context, ProcessApproval) error { return nil })
	assertDurableProcessIntentUnknown(t, again, first.Dispatch)
	if err != nil {
		t.Fatal("unknown process intent replay failed", err)
	}
}

func assertAttemptedProcessUnknown(t *testing.T, receipt processReceipt) {
	t.Helper()
	if !receipt.Activated || receipt.PID == 0 || receipt.Status != ToolEffectUnknown {
		t.Fatal("attempted process receipt did not preserve unknown status", receipt)
	}
}

func readProcessReceipt(t *testing.T, s *Store, c processRequest) processReceipt {
	t.Helper()
	var raw []byte
	if err := s.db.QueryRow(`SELECT receipt FROM studio_process_calls WHERE run_id=? AND call_id=?`, c.Run, c.Call).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var saved processReceipt
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	return saved

}

func assertDurableProcessIntentUnknown(t *testing.T, receipt processReceipt, dispatch string) {
	t.Helper()
	if receipt.Status != ToolEffectUnknown || receipt.PID != 0 || receipt.Dispatch != dispatch {
		t.Fatal("durable process intent was not preserved as unknown", receipt)
	}
}

func TestProcessPreflightDirectoryFailureIsCapabilityUnavailable(t *testing.T) {
	s, c := processFixture(t)
	m, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(m.Admission.Execution.Scratch); err != nil {
		t.Fatal(err)
	}
	call := ToolCall{Lane: c.Lane, Run: c.Run, Invocation: c.Invocation, ID: c.Call, Tool: "process.run", Executable: c.Executable, Args: c.Args}
	err = s.preflightProcessTool(t.Context(), call, &ToolEffectAuthority{Current: func(context.Context, ProcessApproval) error { return nil }})
	if got := classifyToolError(err); got.Code != ToolCodeCapabilityUnavailable || got.Code.Correctable() {
		t.Fatal("process configuration failure was not classified for repair", got)
	}
	var intents int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_process_calls WHERE run_id=?`, c.Run).Scan(&intents); err != nil || intents != 0 {
		t.Fatal("preflight created a process intent", intents, err)
	}
}
