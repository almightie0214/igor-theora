package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func TestTokenReviewerEvidenceFitsCatalogWithoutLosingReport(t *testing.T) {
	report := tokenReviewerReport(t)
	packet := &ReviewerPacket{Specification: "Review the exact candidate", Head: "base", Commit: "candidate", Tree: "tree", Diff: []byte("+Formal validation task A.\n"), Report: ReviewerGateReport{Stdout: report, Outcome: "pass"}}
	before, _ := json.Marshal(packet)
	admission := AdmissionSnapshot{Review: packet, Origin: ExecutionOrigin{NodeRun: &NodeRunRequest{Material: &TaskMaterial{GoalObjective: "goal", TaskObjective: "review task"}}}}
	evidence, err := tokenWorkContext(context.Background(), nil, admission, nil, &tokenWorkEvidence{})
	if err != nil {
		t.Fatal(err)
	}
	request := budgetplan.Request{Observation: budgetplan.Observation{Evidence: evidence}}
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	invocation, model := capacityFixture()
	window := int64(272000)
	model.Context.Window = &window
	invocation.Content = []InvocationContent{{ID: "assessment", Kind: "text", Role: "user", Text: string(raw)}}
	wire, err := EncodeCodexInvocation(invocation, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := measureCodexCapacity(invocation, wire, model)
	if err != nil {
		t.Fatal("supervisor evidence exceeds observed catalog window", observation, err)
	}
	var decoded struct {
		Review struct {
			Diff   reviewerEvidence
			Report reviewerReportContext
		}
	}
	if err := json.Unmarshal(evidence, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Review.Diff.Text != string(packet.Diff) || !strings.HasPrefix(decoded.Review.Report.Stdout.Encoding, "structural-report-rows") {
		t.Fatal("supervisor received opaque review bytes")
	}
	after, _ := json.Marshal(packet)
	if !bytes.Equal(before, after) {
		t.Fatal("supervisor projection changed sealed reviewer evidence")
	}
	assertReviewerReportRoundTrip(t, report)
	t.Logf("supervisor envelope %d bytes, estimate %d / usable %d", len(wire.Body), observation.EstimatedInputTokens, observation.ContextTokens-observation.ReserveTokens)
}

func tokenReviewerReport(t *testing.T) []byte {
	t.Helper()
	if path := os.Getenv("THEORA_TEST_GATE_REPORT"); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	var files []json.RawMessage
	for i := range 2400 {
		files = append(files, json.RawMessage(fmt.Sprintf(`{"path":"source-%d.go","position":{"line":1,"column":1},"logical_lines":4,"test":false,"functions":[{"identity":"f","position":{"line":2,"column":1},"logical_lines":3,"cyclomatic_complexity":1,"nesting_depth":0,"literal":false}]}`, i)))
	}
	raw, err := json.Marshal(map[string]any{"schema_version": 1, "files": files, "findings": []any{}, "exceptions": []any{}, "errors": []any{}, "extra": "retain unknown metadata"})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
