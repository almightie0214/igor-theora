package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"testing"
)

func TestReviewerImplementationProcessEvidence(t *testing.T) {
	f := newReviewerHandoffFixture(t)
	m := RunManifest{ID: "reviewer", Admission: AdmissionSnapshot{Lane: LaneRef{Room: RoomRef{Project: f.project}}, Review: &ReviewerPacket{Implementation: f.implementation}}}
	origin := f.implementation.Provenance.SourceAgentRun
	p := processReceipt{Run: origin, Invocation: "test-inv", Call: "focused", Status: ToolFailed, ExitCode: 1, Stdout: []byte(strings.Repeat("test output\n", 8000)), Stderr: []byte("baseline failure"), Environment: []string{"CREDENTIAL=private-secret"}, Approval: ProcessApproval{ID: "private-approval"}}
	for _, receipt := range []processReceipt{p, {Run: origin, Invocation: "unknown-inv", Call: "unknown", Status: ToolEffectUnknown}} {
		raw, _ := json.Marshal(receipt)
		if _, err := f.store.db.Exec(`INSERT INTO studio_process_calls(run_id,call_id,receipt) VALUES(?,?,?)`, origin, receipt.Call, raw); err != nil {
			t.Fatal(err)
		}
	}
	c := ToolCall{Source: "implementation:processes", Limit: MaxToolOutputBytes}
	index, err := f.store.reviewerEvidenceSource(t.Context(), m, c)
	if err != nil || !bytes.Contains(index, []byte("focused")) || !bytes.Contains(index, []byte("not recorded")) || bytes.Contains(index, []byte("test output")) {
		t.Fatal(string(index), err)
	}
	c.Source, c.OriginRun = p.Call, origin
	want := processToolResult(p).Output
	var got []byte
	for offset := 0; offset < len(want); offset += MaxToolOutputBytes {
		c.Offset = offset
		part, err := f.store.reviewerEvidenceSource(t.Context(), m, c)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, part...)
	}
	if !bytes.Equal(got, want) || bytes.Contains(got, []byte("private-secret")) || bytes.Contains(got, []byte("private-approval")) {
		t.Fatal("process projection lost bytes or exposed authority")
	}
	c.Offset = 0
	c.Source = "unknown"
	if _, err := f.store.reviewerEvidenceSource(t.Context(), m, c); err == nil {
		t.Fatal("unsettled receipt accepted")
	}
	c.Source, c.OriginRun = p.Call, "unrelated-run"
	if _, err := f.store.reviewerEvidenceSource(t.Context(), m, c); err == nil {
		t.Fatal("unrelated run accepted")
	}
	c.OriginRun = origin
	m.Admission.Review.Implementation.Tree = strings.Repeat("a", 40)
	if _, err := f.store.reviewerEvidenceSource(t.Context(), m, c); err == nil {
		t.Fatal("wrong implementation tree accepted")
	}
}

func TestReviewerGateOutputOnDemand(t *testing.T) {
	s, c := reviewerFixture(t)
	var crew map[string]any
	_ = json.Unmarshal([]byte(c.Crew.content), &crew)
	crew["Tools"] = []string{"workspace.read", "source.read"}
	raw, _ := json.Marshal(crew)
	c.Crew, _ = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	m, err := s.AdmitReviewer(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	g, err := ReadStructuralGate(c.Gate)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"gate:stdout": g.Check.Stdout, "gate:stderr": g.Check.Stderr} {
		call := ToolCall{Lane: m.Admission.Lane, Run: m.ID, Invocation: "inv", ID: name, Tool: "source.read", Source: name, Limit: MaxToolOutputBytes}
		result, err := s.DispatchTool(t.Context(), call)
		if err != nil || result.Status != ToolSucceeded || !bytes.Equal(result.Output, data[:min(len(data), MaxToolOutputBytes)]) {
			t.Fatal(result, err)
		}
	}
}
