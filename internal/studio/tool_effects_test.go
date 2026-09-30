package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestProcessEffectReconciliation(t *testing.T) {
	s, c := processFixture(t)
	ctx := context.Background()
	raw, _ := json.Marshal(c)
	r := processReceipt{Run: c.Run, Call: c.Call, Invocation: c.Invocation, RequestDigest: sha256.Sum256(raw), Status: ToolEffectUnknown}
	fresh, err := s.processIntent(ctx, &r)
	if err != nil || !fresh {
		t.Fatalf("intent: %v", err)
	}
	s.Shutdown()
	s, err = OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.spawnProcess(ctx, c, func(context.Context, ProcessApproval) error { return nil })
	if err != nil || again.PID != 0 || again.Dispatch != r.Dispatch {
		t.Fatalf("blind spawn: %+v %v", again, err)
	}
	effects, err := s.ToolEffects(ctx, c.Lane, c.Run, "", 1)
	if err != nil || len(effects) != 1 || effects[0].Kind != "process" {
		t.Fatalf("effects: %+v %v", effects, err)
	}
	if page, err := s.ToolEffects(ctx, c.Lane, c.Run, effects[0].Dispatch, 1); err != nil || len(page) != 0 {
		t.Fatalf("cursor: %+v %v", page, err)
	}
	lost := errors.New("lost acknowledgment")
	var first ToolQuarantine
	if err = s.ReconcileToolEffects(ctx, c.Lane, c.Run, func(_ context.Context, q ToolQuarantine) error { first = q; return lost }); !errors.Is(err, lost) {
		t.Fatal(err)
	}
	if err = s.ReconcileToolEffects(ctx, c.Lane, c.Run, func(_ context.Context, q ToolQuarantine) error {
		if q != first {
			t.Fatal("changed retry")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestToolExecutorIdentityFence(t *testing.T) {
	s, c := processFixture(t)
	raw, _ := json.Marshal(ToolResult{Run: c.Run, Call: c.Call, Invocation: c.Invocation, Status: ToolEffectUnknown})
	if _, err := s.db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt) VALUES(?,?,?,?)`, c.Run, c.Call, make([]byte, 32), raw); err != nil {
		t.Fatal(err)
	}
	r := processReceipt{Run: c.Run, Call: c.Call, Invocation: c.Invocation, Status: ToolEffectUnknown}
	if _, err := s.processIntent(context.Background(), &r); !errors.Is(err, ErrConflict) {
		t.Fatalf("cross executor: %v", err)
	}
}

func TestAbsentToolEffectDigestRejectsExistingIntent(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "absent-effect.sqlite"))
	c := manifestFixture(t, s)
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := s.AbsentToolEffectDigest(ctx, c.Lane, m.ID, "file", "write")
	if err != nil || digest == ([32]byte{}) {
		t.Fatal(digest, err)
	}
	receipt, _ := json.Marshal(ToolResult{Run: m.ID, Invocation: "inv", Call: "write", Status: ToolEffectUnknown})
	if _, err = s.db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt) VALUES(?,?,?,?)`, m.ID, "write", make([]byte, 32), receipt); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AbsentToolEffectDigest(ctx, c.Lane, m.ID, "file", "write"); !errors.Is(err, ErrConflict) {
		t.Fatal("existing intent reported absent", err)
	}
}

func TestToolEffectLostResult(t *testing.T) {
	for _, after := range []bool{false, true} {
		t.Run(map[bool]string{false: "before-dispatch", true: "after-dispatch"}[after], func(t *testing.T) {
			ctx := context.Background()
			_, s := openJournal(t, filepath.Join(t.TempDir(), "effects.sqlite"))
			c := manifestFixture(t, s)
			c.Execution.Workspace = t.TempDir()
			var crew map[string]any
			_ = json.Unmarshal([]byte(c.Crew.content), &crew)
			crew["Tools"] = []string{"workspace.write"}
			data, _ := json.Marshal(crew)
			c.Crew, _ = CaptureCrewMaterial(data, sha256.Sum256(data))
			m, err := admitSessionFixture(s, ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			call := ToolCall{Lane: c.Lane, Run: m.ID, Invocation: "inv", ID: "write", Tool: "workspace.write", Path: "once", Content: []byte("original")}
			// Persist precisely the pre-I/O receipt, without a production crash hook.
			raw, _ := json.Marshal(call)
			digest := sha256.Sum256(raw)
			receipt, _ := json.Marshal(ToolResult{Run: m.ID, Invocation: "inv", Call: "write", Status: ToolEffectUnknown})
			if _, err = s.db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt) VALUES(?,?,?,?)`, m.ID, "write", digest[:], receipt); err != nil {
				t.Fatal(err)
			}
			if after {
				if err = os.WriteFile(filepath.Join(c.Execution.Workspace, "once"), []byte("external"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			s.Shutdown()
			s, err = OpenStore(ctx, s.db)
			if err != nil {
				t.Fatal(err)
			}
			r, err := s.DispatchTool(ctx, call)
			if err != nil || r.Status != ToolEffectUnknown {
				t.Fatalf("replay: %+v %v", r, err)
			}
			got, err := os.ReadFile(filepath.Join(c.Execution.Workspace, "once"))
			if after {
				if err != nil || string(got) != "external" {
					t.Fatalf("reexecuted: %q %v", got, err)
				}
			} else if !os.IsNotExist(err) {
				t.Fatalf("blind replay: %v", err)
			}
			assertLostToolQuarantine(t, s, c, m)
		})
	}
}

func assertLostToolQuarantine(t *testing.T, s *Store, c AdmissionCommand, m RunManifest) {
	ctx := context.Background()
	effects, err := s.ToolEffects(ctx, c.Lane, m.ID, "", 10)
	if err != nil || len(effects) != 1 || effects[0].Status != ToolEffectUnknown {
		t.Fatalf("effects: %+v %v", effects, err)
	}
	var first ToolQuarantine
	for i := 0; i < 2; i++ {
		err = s.ReconcileToolEffects(ctx, c.Lane, m.ID, func(_ context.Context, q ToolQuarantine) error {
			if i == 0 {
				first = q
			} else if q != first {
				t.Fatal("unstable quarantine")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if first.RunID != c.Origin.WorkExecution.RunID || first.ClaimToken != c.Origin.WorkExecution.ClaimToken || first.EffectState != "unknown" || first.Class != "effect_unknown" {
		t.Fatalf("binding: %+v", first)
	}
	foreign := c.Lane
	foreign.Agent = "other"
	if _, err = s.ToolEffects(ctx, foreign, m.ID, "", 10); err == nil {
		t.Fatal("foreign effects exposed")
	}
}
