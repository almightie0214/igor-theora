package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func inputSourceFixture(t *testing.T) (*Store, RunManifest, ToolCall) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "input-source.sqlite"))
	c := manifestFixture(t, s)
	var crew map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &crew); err != nil {
		t.Fatal(err)
	}
	crew["Tools"] = []string{"source.read"}
	raw, err := json.Marshal(crew)
	if err != nil {
		t.Fatal(err)
	}
	c.Crew, err = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	binding := json.RawMessage(`{"ID":"input-artifact","Project":"p","ProducerRun":"producer","Type":"text"}`)
	payload := []byte("PRIVATE_INPUT_BYTES")
	c.Origin.WorkExecution.Inputs, err = json.Marshal(map[string]json.RawMessage{"PRIVATE_INPUT_PORT": binding})
	if err != nil {
		t.Fatal(err)
	}
	c.Origin.WorkExecution.Material.Inputs = map[string]InputMaterial{
		"PRIVATE_INPUT_PORT": {Binding: binding, Payload: payload, Digest: sha256.Sum256(payload)},
	}
	m, err := admitSessionFixture(s, t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	call := ToolCall{Lane: c.Lane, Run: m.ID, Invocation: "read", ID: "read", Tool: "source.read", Source: "input:PRIVATE_INPUT_PORT", Limit: MaxToolOutputBytes}
	return s, m, call
}

func TestInputSourceMissingHandleRequiresArgumentCorrection(t *testing.T) {
	s, _, call := inputSourceFixture(t)
	call.Source = "input:submission_recovery"
	data, err := s.toolSource(t.Context(), call)
	got := classifyToolError(err)
	if len(data) != 0 || got == nil || got.Code != ToolCodeInvalidArgument || !got.Code.Correctable() || got.Code.NextAction() != "correct_arguments" || errors.Is(err, ErrConflict) {
		t.Fatalf("missing input must correct arguments: %v", err)
	}
	if !strings.Contains(got.Message, "ExactOpen") || !strings.Contains(got.Message, "Inputs") {
		t.Fatal("missing exact-open guidance")
	}
	raw, err := json.Marshal(got)
	if err != nil || bytes.Contains(raw, []byte("PRIVATE_INPUT_PORT")) || bytes.Contains(raw, []byte("PRIVATE_INPUT_BYTES")) {
		t.Fatal("argument correction disclosed private input", err)
	}
	result, err := s.DispatchTool(t.Context(), call)
	if err != nil || result.Status != ToolFailed || string(result.Output) != got.Message {
		t.Fatal("broker lost input argument guidance", err)
	}
}

func TestInputSourceValidHandleKeepsExactReadAndAuthority(t *testing.T) {
	s, _, call := inputSourceFixture(t)
	call.Offset, call.Limit = 8, 5
	result, err := s.DispatchTool(t.Context(), call)
	if err != nil || result.Status != ToolSucceeded || string(result.Output) != "INPUT" {
		t.Fatal("exact bounded input read changed", err)
	}
	call.ID = "out-of-range"
	call.Offset = len("PRIVATE_INPUT_BYTES") + 1
	_, err = s.toolSource(t.Context(), call)
	if !errors.Is(err, ErrConflict) || classifyToolError(err).Code != ToolCodeInvestigationRequired {
		t.Fatal("range conflict became argument correction", err)
	}
	call.ID, call.Source = "foreign-lane", "input:submission_recovery"
	call.Lane.Agent = "other-agent"
	if _, err = s.DispatchTool(t.Context(), call); err == nil || classifyToolError(err).Code == ToolCodeInvalidArgument {
		t.Fatal("foreign lane reached input argument correction", err)
	}
}

func TestInputSourcePayloadTamperingKeepsInvestigationBoundary(t *testing.T) {
	s, m, call := inputSourceFixture(t)
	input := m.Admission.Origin.WorkExecution.Material.Inputs["PRIVATE_INPUT_PORT"]
	input.Payload = []byte("tampered") // Retain the original digest.
	m.Admission.Origin.WorkExecution.Material.Inputs["PRIVATE_INPUT_PORT"] = input
	raw, err := json.Marshal(m.Admission)
	if err != nil {
		t.Fatal(err)
	}
	// Corrupt only this disposable fixture's immutable admission.
	if _, err = s.db.Exec(`DROP TRIGGER studio_runs_no_update`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`UPDATE studio_runs SET admission=? WHERE run_id=?`, raw, m.ID); err != nil {
		t.Fatal(err)
	}
	data, err := s.toolSource(t.Context(), call)
	got := classifyToolError(err)
	if len(data) != 0 || !errors.Is(err, ErrConflict) || got.Code != ToolCodeInvestigationRequired || got.Code.Correctable() || got.Code.NextAction() != "inspect_owner_evidence" {
		t.Fatal("payload tampering lost integrity boundary", err)
	}
}
