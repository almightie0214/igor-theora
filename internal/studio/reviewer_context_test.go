package studio

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestReviewerContextPreservesBinaryAndText(t *testing.T) {
	binary := []byte{0xff, 0x00, 0xfe}
	p := &ReviewerPacket{Diff: []byte("diff --git a/x b/x\n+한글\n"), Sources: map[string][]byte{"binary": binary}, Report: ReviewerGateReport{Stderr: []byte("warning\n")}}
	raw, err := reviewerContext(p)
	if err != nil {
		t.Fatal(err)
	}
	var projected struct {
		Diff    reviewerEvidence
		Sources map[string]reviewerEvidence
		Report  reviewerReportContext
	}
	if err = json.Unmarshal(raw, &projected); err != nil {
		t.Fatal(err)
	}
	if projected.Diff.Text != string(p.Diff) || projected.Report.Stderr.Text != "warning\n" || projected.Sources["binary"].Encoding != "base64" || !bytes.Equal(projected.Sources["binary"].Base64, binary) {
		t.Fatal("context evidence lost bytes", string(raw))
	}
	if !bytes.Equal(p.Sources["binary"], binary) {
		t.Fatal("projection mutated durable packet")
	}
}
