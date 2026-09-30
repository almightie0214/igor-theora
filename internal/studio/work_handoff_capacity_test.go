package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestFreshWorkHandoffAdmitsLargeInputsWithoutDuplicatingPayloads(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "handoff-capacity.sqlite"))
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
	source, err := admitSessionFixture(s, t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	q := *source.Admission.Origin.WorkExecution
	q.RunID = "fresh-large-inputs"
	material := *q.Material
	material.Inputs = map[string]InputMaterial{}
	bindings := map[string]json.RawMessage{}
	for _, port := range []string{"left", "right"} {
		binding := json.RawMessage(`{"ID":"` + port + `","Project":"p","ProducerRun":"producer","Type":"text"}`)
		payload := []byte(strings.Repeat("x", 1048576))
		bindings[port] = binding
		material.Inputs[port] = InputMaterial{Binding: binding, Digest: sha256.Sum256(payload), Payload: payload}
	}
	q.Material = &material
	q.Inputs, err = json.Marshal(bindings)
	if err != nil {
		t.Fatal(err)
	}
	facts := json.RawMessage(`{"Evidence":"owner-result-digest","Claim":"verify the scoped result","Unverified":"Prior diagnosis is a claim; verify it against current code and cited owner evidence."}`)
	p, err := s.PrepareWorkSession(t.Context(), PrepareWorkSessionCommand{Project: q.Project, CommandID: "prepare-large-inputs", WorkflowRun: q.WorkflowRun, Purpose: q.SessionPurpose, ContextKey: q.ContextKey, Fresh: true, Handoff: WorkSessionHandoff{Goal: q.Goal, Task: q.Task, Reason: "fresh perspective", Facts: facts, SourceExecution: source.Admission.Origin.WorkExecution.RunID, WriterEnded: true}})
	if err != nil {
		t.Fatal(err)
	}
	bindFixtureSessionPreparation(&q, p)
	c.Origin.WorkExecution = &q
	m, err := s.Admit(t.Context(), c)
	if err != nil {
		t.Fatal("fresh admission rejected two valid 1MiB inputs", err)
	}
	assertLargeHandoffContext(t, s, m, material.Inputs)
}

func assertLargeHandoffContext(t *testing.T, s *Store, m RunManifest, inputs map[string]InputMaterial) {
	t.Helper()
	raw, err := json.Marshal(m.Admission)
	if err != nil || len(raw) >= MaxManifestBytes {
		t.Fatal("fresh admission exceeds storage bound", len(raw), err)
	}
	base, err := protectedTaskBase(m.Admission)
	if err != nil || len(base) > 15000 || bytes.Contains(base, []byte("eHh4eHh4eHh4")) {
		t.Fatal("protected context duplicated full input payloads", len(base), err)
	}
	if m.Admission.SessionPreparation == nil || !bytes.Contains(base, m.Admission.SessionPreparation.Handoff.Facts) {
		t.Fatal("protected context omitted fresh evidence and unverified diagnosis")
	}
	for port, input := range inputs {
		if !bytes.Contains(base, []byte("source.read Source=input:"+port)) {
			t.Fatal("protected context lost exact input handle", port)
		}
		var recovered []byte
		for offset := 0; offset < len(input.Payload); offset += MaxToolOutputBytes {
			chunk, err := s.toolSource(t.Context(), ToolCall{Lane: m.Admission.Lane, Run: m.ID, Source: "input:" + port, Offset: offset, Limit: MaxToolOutputBytes})
			if err != nil {
				t.Fatal(err)
			}
			recovered = append(recovered, chunk...)
		}
		if sha256.Sum256(recovered) != input.Digest {
			t.Fatal("fresh exact-open changed original payload", port)
		}
	}
}
