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
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "process.sqlite"))
	c := manifestFixture(t, s)
	c.Execution.Workspace = t.TempDir()
	c.Execution.Scratch = c.Execution.Workspace
	c.Execution.Profile = "trusted-local-" + runtime.GOOS
	c.Execution.Platform = runtime.GOOS + "/" + runtime.GOARCH
	var crew map[string]any
	_ = json.Unmarshal([]byte(c.Crew.content), &crew)
	crew["Tools"] = []string{"process.run"}
	data, _ := json.Marshal(crew)
	c.Crew, _ = CaptureCrewMaterial(data, sha256.Sum256(data))
	a, err := approveProcessFixture(s, context.Background(), ApprovalCommand{Project: c.Lane.Room.Project, Command: "approve", Approver: "operator", PolicyRevision: "policy-1", Profile: c.Execution.Profile, Platform: c.Execution.Platform, ScopeDigest: c.Execution.ScopeDigest, ApprovedAt: time.Now().Add(-time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	c.Execution.ApprovalID = a.ID
	m, err := s.Admit(context.Background(), c)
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
	authority := &ProcessToolAuthority{Current: func(context.Context, ProcessApproval) error { return nil }}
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
	if _, err = s.spawnProcess(context.Background(), c, func(context.Context, ProcessApproval) error { return nil }); err == nil {
		t.Fatal("revoked approval accepted")
	}
}
