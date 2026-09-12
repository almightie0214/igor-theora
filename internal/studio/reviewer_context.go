package studio

import (
	"encoding/json"
	"unicode/utf8"
)

// Durable packet bytes stay exact. The provider sees readable UTF-8 evidence;
// binary blobs are explicitly labelled, never silently replaced or decoded as text.
type reviewerEvidence struct {
	Encoding string
	Text     string `json:",omitempty"`
	Base64   []byte `json:",omitempty"`
}

type reviewerReportContext struct {
	ReviewerGateReport
	Stdout, Stderr reviewerEvidence
}

func reviewerEvidenceText(data []byte) reviewerEvidence {
	if utf8.Valid(data) {
		return reviewerEvidence{Encoding: "utf-8", Text: string(data)}
	}
	return reviewerEvidence{Encoding: "base64", Base64: data}
}

func reviewerContext(p *ReviewerPacket) ([]byte, error) {
	sources := make(map[string]reviewerEvidence, len(p.Sources))
	for path, data := range p.Sources {
		sources[path] = reviewerEvidenceText(data)
	}
	return json.Marshal(struct {
		*ReviewerPacket
		Diff    reviewerEvidence
		Sources map[string]reviewerEvidence
		Report  reviewerReportContext
	}{p, reviewerEvidenceText(p.Diff), sources, reviewerReportContext{
		ReviewerGateReport: p.Report,
		Stdout:             reviewerReportEvidence(p.Report.Stdout), Stderr: reviewerEvidenceText(p.Report.Stderr),
	}})
}
