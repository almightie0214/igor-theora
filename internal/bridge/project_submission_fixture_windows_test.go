//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/almightie0214/igor-theora/internal/studio"
)

// Characterize the scripted provider response, separately from the production
// authoring test that actually executes and retains every Tool/owner receipt.
func TestProductFixtureImplementationSubmission(t *testing.T) {
	review := json.RawMessage(`{"Findings":[{"ID":"review-P1"},{"ID":"review-P2"}]}`)
	for _, tc := range []struct {
		name, contract string
		assignment     *studio.FixAssignmentMaterial
		findings       []string
	}{
		{name: "initial", contract: "implementation_result"},
		{name: "original_implementer_review_fix", contract: "implementation_result", assignment: &studio.FixAssignmentMaterial{Mode: "original_implementer_resume", Round: 2, Review: review}, findings: []string{"review-P1", "review-P2"}},
		{name: "isolated_review_fix", contract: "revised_artifact", assignment: &studio.FixAssignmentMaterial{Mode: "isolated_fixer", Round: 2, Review: review}, findings: []string{"review-P1", "review-P2"}},
		{name: "conflict_without_review_findings", contract: "implementation_result", assignment: &studio.FixAssignmentMaterial{Mode: "original_implementer_resume", Round: 2, Conflict: &studio.FixAssignmentConflictSource{Source: "source"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			submission := productFixtureSubmission(t, tc.contract, tc.assignment)
			if submission.Contract != tc.contract || submission.Summary == "" || submission.Reference != "" || submission.Verdict != "" || submission.Findings != nil {
				t.Fatalf("fixture mixed implementation submission with owner/review fields: %+v", submission)
			}
			var got []string
			for _, disposition := range submission.Dispositions {
				if disposition.Status != "applied" || disposition.Evidence == "" {
					t.Fatalf("fixture lost correction evidence: %+v", disposition)
				}
				got = append(got, disposition.Finding)
			}
			if !slices.Equal(got, tc.findings) {
				t.Fatalf("fixture dispositions must cover only the supplied Review findings: got=%v want=%v", got, tc.findings)
			}
		})
	}
}

func productFixtureSubmission(t *testing.T, contract string, assignment *studio.FixAssignmentMaterial) studio.LoopOutput {
	t.Helper()
	projection := map[string]any{}
	if assignment != nil {
		raw, err := json.Marshal(assignment)
		if err != nil {
			t.Fatal(err)
		}
		projection["assignment"] = map[string]any{"Text": string(raw), "Size": len(raw)}
	}
	inputs, err := json.Marshal(map[string]any{"Inputs": projection})
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(map[string]any{
		"instructions": contract,
		"tools":        []any{map[string]string{"name": "workspace_write"}},
		"input": []any{
			map[string]any{"type": "message", "role": "user", "content": []any{map[string]string{"type": "input_text", "text": string(inputs)}}},
			map[string]string{"type": "function_call_output", "call_id": "write-source", "output": `{"status":"succeeded"}`},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	f := &sessionFixture{}
	f.model(response, httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(wire)))
	request := studio.InvocationRequest{
		ID: "fixture-submission", Scope: studio.InvocationScope{Provider: "openai", Principal: "fixture", Model: "fixture", Protocol: studio.CodexProtocol},
		RouteRevision: "fixture", CapabilityRevision: "fixture", OutputContract: contract,
		Content: []studio.InvocationContent{{ID: "input", Kind: "text", Role: "user", Text: "submit the completed fixture work"}},
	}
	decoded, err := studio.DecodeCodexInvocation(request, response.Body.Bytes())
	if err != nil || len(decoded.Result.Content) != 1 {
		t.Fatalf("invalid fixture provider stream: %+v error=%v", decoded, err)
	}
	var submission studio.LoopOutput
	if err := json.Unmarshal([]byte(decoded.Result.Content[0].Text), &submission); err != nil {
		t.Fatal(err)
	}
	return submission
}
