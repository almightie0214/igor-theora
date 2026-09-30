package studio

import (
	"crypto/sha256"
	"encoding/json"
	"testing"
)

func TestToolWriterEvidenceDistinguishesUnknownIntent(t *testing.T) {
	_, s := openJournal(t, t.TempDir()+"/writer.sqlite")
	c := manifestFixture(t, s)
	c.Execution.Workspace = t.TempDir()
	var material map[string]any
	_ = json.Unmarshal([]byte(c.Crew.content), &material)
	material["Tools"] = []string{"workspace.write"}
	data, _ := json.Marshal(material)
	c.Crew, _ = CaptureCrewMaterial(data, sha256.Sum256(data))
	m, err := admitSessionFixture(s, t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	call := ToolCall{Lane: c.Lane, Run: m.ID, Invocation: "inv", ID: "write", Tool: "workspace.write", Path: "partial.txt", Content: []byte("kept")}
	result, err := s.DispatchTool(t.Context(), call)
	if err != nil || !result.WriterEnded {
		t.Fatal("synchronous writer completion missing", result, err)
	}
	// A final partial-effect result and an intent remain different even though
	// both use effect_unknown; resource release never depends on status alone.
	for _, ended := range []bool{false, true} {
		result.Status, result.WriterEnded = ToolEffectUnknown, ended
		raw, _ := json.Marshal(result)
		if _, err := s.db.Exec(`UPDATE studio_tool_calls SET receipt=? WHERE run_id=? AND call_id=?`, raw, m.ID, call.ID); err != nil {
			t.Fatal(err)
		}
		effects, err := s.ToolEffects(t.Context(), c.Lane, m.ID, "", 10)
		if err != nil || len(effects) != 1 || effects[0].LocalWriterEnded != ended || effects[0].Status != ToolEffectUnknown {
			t.Fatal("lost writer/effect distinction", ended, effects, err)
		}
	}
}

func TestProtectedToolResourceCanChooseAnotherTool(t *testing.T) {
	cause := classifyToolError(ErrToolResourceProtected)
	if cause.Code != ToolCodeResourceProtected || !cause.Code.Correctable() || cause.Code.NextAction() != "observe_original_effect_or_choose_nonconflicting_tool" {
		t.Fatal(cause)
	}
}
