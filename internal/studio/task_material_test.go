package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskMaterialExactOpenAndImmutableReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "material.sqlite")
	db, s := openJournal(t, path)
	c := manifestFixture(t, s)
	var crew map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &crew); err != nil {
		t.Fatal(err)
	}
	crew["Tools"] = []string{"source.read"}
	raw, _ := json.Marshal(crew)
	c.Crew, _ = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	binding := json.RawMessage(`{"ID":"artifact","Project":"p","ProducerRun":"producer","Type":"text"}`)
	payload := []byte(strings.Repeat("large-input-canary", 4096))
	c.Origin.WorkExecution.Inputs, _ = json.Marshal(map[string]json.RawMessage{"in": binding})
	c.Origin.WorkExecution.Material.Inputs = map[string]InputMaterial{"in": {Binding: binding, Digest: sha256.Sum256(payload), Payload: payload}}
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := protectedTaskAdmission(m.Admission)
	if err != nil {
		t.Fatal(err)
	}
	envelope, _ := json.Marshal(projected)
	if len(envelope) > 12000 || !bytes.Contains(envelope, []byte("input:in")) || !bytes.Contains(envelope, []byte("large-input-canary")) {
		t.Fatal("unbounded or metadata-only projection")
	}
	call := ToolCall{Lane: c.Lane, Run: m.ID, Invocation: "read", ID: "read", Tool: "source.read", Source: "input:in", Limit: MaxToolOutputBytes}
	assertInputSource(t, s, call, payload)
	c.Origin.WorkExecution.Material.Inputs["in"] = InputMaterial{Binding: binding, Payload: []byte("replacement"), Digest: sha256.Sum256([]byte("replacement"))}
	if _, err := admitSessionFixture(s, ctx, c); err == nil {
		t.Fatal("admission payload replaced")
	}
	db.Close()
	_, s = openJournal(t, path)
	after, err := s.Manifest(ctx, m.Admission.Lane, m.ID)
	if err != nil || after.Digest != m.Digest {
		t.Fatal("receipt changed", err)
	}
	projectedAgain, err := protectedTaskAdmission(after.Admission)
	afterBytes, _ := json.Marshal(projectedAgain)
	if err != nil || !bytes.Equal(envelope, afterBytes) {
		t.Fatal("projection changed after reopen", err)
	}
	assertInputSource(t, s, call, payload)
}

func assertInputSource(t *testing.T, s *Store, call ToolCall, payload []byte) {
	t.Helper()
	ctx := context.Background()
	var recovered []byte
	for offset := 0; offset < len(payload); offset += MaxToolOutputBytes {
		call.Offset = offset
		chunk, err := s.toolSource(ctx, call)
		if err != nil {
			t.Fatal(err)
		}
		recovered = append(recovered, chunk...)
	}
	if sha256.Sum256(recovered) != sha256.Sum256(payload) {
		t.Fatal("original digest mismatch")
	}
	result, err := s.DispatchTool(ctx, call)
	if err != nil || result.Status != ToolSucceeded {
		t.Fatal(result, err)
	}
	foreign := call
	foreign.Run = "other-run"
	if _, err := s.DispatchTool(ctx, foreign); err == nil {
		t.Fatal("foreign Run opened source")
	}
	foreign = call
	foreign.Lane.Agent = "other-agent"
	if _, err := s.DispatchTool(ctx, foreign); err == nil {
		t.Fatal("foreign Lane opened source")
	}
}

func TestTaskMaterialMissingAndAuthorityFailClosed(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "legacy.sqlite"))
	c := manifestFixture(t, s)
	c.Origin.WorkExecution.Material = nil
	if _, err := admitSessionFixture(s, t.Context(), c); err == nil {
		t.Fatal("missing current work material admitted")
	}
	m := RunManifest{Admission: AdmissionSnapshot{Crew: json.RawMessage(c.Crew.content), Origin: c.Origin}}
	if _, err := protectedTaskAdmission(m.Admission); err != ErrContextCapacity {
		t.Fatal("missing material authorized", err)
	}
	c.Origin.WorkExecution.Material = &TaskMaterial{GoalObjective: "goal", TaskObjective: "task", WorkUnit: json.RawMessage(`{"ID":"n"}`)}
	c.Origin.WorkExecution.Material.Inputs = map[string]InputMaterial{"in": {Payload: []byte("missing digest")}}
	if _, err := admitSessionFixture(s, context.Background(), c); err == nil {
		t.Fatal("invalid input accepted")
	}
	input := InputMaterial{Payload: []byte(strings.Repeat("x", 4096))}
	input.Digest = sha256.Sum256(input.Payload)
	m.Admission.Origin.WorkExecution.Material = &TaskMaterial{Inputs: map[string]InputMaterial{"in": input}}
	if _, err := protectedTaskAdmission(m.Admission); err != ErrContextCapacity {
		t.Fatal("large input without authority", err)
	}
}
