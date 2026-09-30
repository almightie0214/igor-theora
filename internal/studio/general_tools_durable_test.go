package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPatchDurableReplayConflictAndUnknown(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "patch.sqlite"))
	c := manifestFixture(t, s)
	c.Execution.Workspace = t.TempDir()
	var material map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	material["Tools"] = []string{"workspace.patch", "workspace.read"}
	raw, _ := json.Marshal(material)
	c.Crew, _ = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	call := ToolCall{Lane: c.Lane, Run: m.ID, Invocation: "inv", ID: "patch", Tool: "workspace.patch", Files: []PatchFile{{Path: "a", Operation: "create", Content: "first"}}}
	r, err := s.DispatchTool(ctx, call)
	if err != nil || r.Status != ToolSucceeded {
		t.Fatalf("patch: %+v %v", r, err)
	}
	s.Shutdown()
	s, err = OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := s.DispatchTool(ctx, call)
	if err != nil || replay.Digest != r.Digest {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	call.Files[0].Content = "second"
	if _, err = s.DispatchTool(ctx, call); err == nil {
		t.Fatal("payload conflict accepted")
	}
	call.ID = "unknown"
	raw, _ = json.Marshal(call)
	digest := sha256.Sum256(raw)
	receipt, _ := json.Marshal(ToolResult{Run: call.Run, Invocation: call.Invocation, Call: call.ID, Status: ToolEffectUnknown})
	if _, err = s.db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt) VALUES(?,?,?,?)`, call.Run, call.ID, digest[:], receipt); err != nil {
		t.Fatal(err)
	}
	r, err = s.DispatchTool(ctx, call)
	if err != nil || r.Status != ToolEffectUnknown {
		t.Fatalf("unknown replay: %+v %v", r, err)
	}
	data, err := os.ReadFile(filepath.Join(c.Execution.Workspace, "a"))
	if err != nil || string(data) != "first" {
		t.Fatalf("blind replay: %s %v", data, err)
	}
}

func TestGeneralProcessReceiptReplayAndAuthority(t *testing.T) {
	s, c := processFixture(t)
	ctx := withWorkspaceObservation(context.Background())
	call := ToolCall{Lane: c.Lane, Run: c.Run, Invocation: c.Invocation, ID: c.Call, Tool: "process.run", Executable: c.Executable, Args: c.Args}
	if _, err := s.DispatchTool(ctx, call); err == nil {
		t.Fatal("untrusted direct process accepted")
	}
	authority := &ToolEffectAuthority{Current: func(context.Context, ProcessApproval) error { return nil }}
	result, err := s.dispatchTool(ctx, call, authority)
	want := ToolEffectUnknown
	if runtime.GOOS == "windows" {
		want = ToolSucceeded
	}
	if err != nil || result.Status != want {
		t.Fatalf("native process: %+v %v", result, err)
	}
	again, err := s.dispatchTool(ctx, call, authority)
	if err != nil || again.Digest != result.Digest || again.Status != want {
		t.Fatalf("process replay: %+v %v", again, err)
	}
	call.Args = append(call.Args, "changed")
	if _, err = s.dispatchTool(ctx, call, authority); err == nil {
		t.Fatal("process payload conflict accepted")
	}
}

func TestNativeProcessSettlementRequiresCompleteEffect(t *testing.T) {
	for _, stop := range []string{"", "canceled", "timeout"} {
		for _, code := range []int{0, 1} {
			r := processReceipt{Status: ToolEffectUnknown, Activated: true, Exited: true, DrainComplete: true, DescendantsCleared: true, StopReason: stop, ExitCode: code}
			settleNativeProcess(&r)
			want := ToolEffectUnknown
			if stop == "" {
				want = ToolSucceeded
				if code != 0 {
					want = ToolFailed
				}
			}
			if r.Status != want {
				t.Fatalf("stop=%q exit=%d: got %s, want %s", stop, code, r.Status, want)
			}
		}
	}
	for _, incomplete := range []func(*processReceipt){
		func(r *processReceipt) { r.DrainComplete = false },
		func(r *processReceipt) { r.DescendantsCleared = false },
		func(r *processReceipt) { r.WaitError = "wait unavailable" },
		func(r *processReceipt) { r.SignalError = "signal unavailable" },
	} {
		r := processReceipt{Status: ToolEffectUnknown, Activated: true, Exited: true, DrainComplete: true, DescendantsCleared: true}
		incomplete(&r)
		settleNativeProcess(&r)
		if r.Status != ToolEffectUnknown {
			t.Fatalf("incomplete lifecycle promoted: %+v", r)
		}
	}
}
