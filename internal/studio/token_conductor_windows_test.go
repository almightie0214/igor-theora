package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func tokenPolicyFixture(t *testing.T, c *AdmissionCommand, route *admittedRoute) {
	t.Helper()
	var material map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	contract := "Independent budget Conductor contract"
	digest := sha256.Sum256([]byte(contract))
	material["Contract"] = map[string]any{"Digest": digest, "Content": contract}
	material["Role"] = map[string]any{"ID": "budget-conductor", "Output": "token_assessment"}
	material["Agent"] = map[string]any{"ID": "supervisor"}
	material["Route"], material["Tools"] = route, []string{}
	raw, _ := json.Marshal(material)
	c.Budget.Supervisor = raw
	c.Budget.Allocation = &budgetplan.Policy{Reference: "authorized-policy", Supervisor: fmt.Sprintf("%x", digest)}
}

func tokenAssessmentStream(a budgetplan.Assessment) string {
	raw, _ := json.Marshal(a)
	old, _ := json.Marshal(`{"contract":"findings_and_verdict","summary":"reviewed","verdict":"pass","findings":[]}`)
	next, _ := json.Marshal(string(raw))
	return strings.ReplaceAll(nativeFinalStream(), string(old), string(next))
}

func TestParseTokenAssessmentRejectsWrongRequestIdentity(t *testing.T) {
	assessment := budgetplan.Assessment{Request: "model-selected", State: "complete", Evidence: []string{"task"}}
	raw, _ := json.Marshal(assessment)
	result := InvocationResult{Content: []InvocationContent{{Kind: "text", Role: "assistant", Text: string(raw)}}, Terminal: InvocationTerminal{Reason: "completed", Delivery: "received", Effect: "ended"}}
	parsed, err := parseTokenAssessment("owner-request", result)
	if !errors.Is(err, ErrConflict) || parsed.Request != "model-selected" || !strings.Contains(err.Error(), `Request must equal "owner-request"`) {
		t.Fatal("wrong request identity must be rejected with actionable correction", parsed.Request, err)
	}
}

func readTokenRequest(r *http.Request) (budgetplan.Request, bool) {
	var body struct {
		Input []struct{ Content []struct{ Text string } }
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	for _, item := range body.Input {
		for _, content := range item.Content {
			var request budgetplan.Request
			if json.Unmarshal([]byte(content.Text), &request) == nil && request.ID != "" {
				return request, true
			}
		}
	}
	return budgetplan.Request{}, false
}

func TestTokenConductorProductionLoop(t *testing.T) {
	s, c, reserve := configuredProductionRoute(t, false, func(c *AdmissionCommand, r *admittedRoute) { tokenPolicyFixture(t, c, r) })
	var allocation budgetplan.Allocation
	assessments, grants, workers := 0, 0, 0
	port := &TokenAllocationPort{
		Read: func(_ context.Context, _ string, p budgetplan.Policy) (budgetplan.Allocation, error) {
			allocation.Policy = p
			return allocation, nil
		},
		Grant: func(_ context.Context, r budgetplan.Request, a budgetplan.Assessment, guard func(func() error) error) (budgetplan.Grant, error) {
			var g budgetplan.Grant
			err := guard(func() error { var err error; g, err = budgetplan.Decide(r, a); return err })
			if err == nil {
				grants++
				allocation = g.Allocation
				if grants == 2 {
					return budgetplan.Grant{}, errors.New("fixture: grant committed but reply lost")
				}
			}
			return g, err
		},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(payload))
		request, supervisor := readTokenRequest(r)
		if supervisor {
			assessments++
			need := uint64(4)
			if assessments > 1 {
				need = 1000
			}
			a := budgetplan.Assessment{Request: request.ID, State: "advancing", Evidence: []string{"task"}, Plan: "review evidence", Remaining: []budgetplan.WorkEstimate{{Work: "review", Basis: "inspect source and submit", Calls: 1, InputPerCall: need, OutputPerCall: need}}, MarginBasis: "no extra margin", Assumptions: "fixture", Confidence: "medium"}
			if assessments > 1 {
				a.State, a.Correction = "repeated_error", "Read the actual failure receipt before trying a different hypothesis."
			}
			fmt.Fprint(w, tokenAssessmentStream(a))
			return
		}
		workers++
		if workers == 2 && !strings.Contains(string(payload), "Read the actual failure receipt") {
			t.Error("supervisory correction missing from next worker request")
		}
		if workers == 1 {
			fmt.Fprint(w, codecStream())
			return
		}
		fmt.Fprint(w, nativeFinalStream())
	}))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	httpExecutor.transport.endpoint = server.URL
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 2}, AllocationPort: port}
	result, err := NewAgentExecutor(s, reserve).ExecuteCodex(context.Background(), command, httpExecutor)
	if !errors.Is(err, ErrRunWaiting) {
		t.Fatal("missing interrupted grant response", err)
	}
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	httpExecutor.store = reopened
	result, err = NewAgentExecutor(reopened, reserve).ExecuteCodex(context.Background(), command, httpExecutor)
	if err != nil || result.Outcome != "completed" {
		t.Fatalf("workers=%d assessments=%d grants=%d outcome=%s err=%v", workers, assessments, grants, result.Outcome, err)
	}
	if workers != 2 || assessments != 2 || grants != 2 {
		t.Fatalf("workers=%d assessments=%d grants=%d", workers, assessments, grants)
	}
	used, samples, err := tokenUsage(*result.Budget)
	if err != nil || used == nil || len(samples) != 2 || len(result.Budget.InvocationMeters) != 4 {
		t.Fatal(used, samples, err)
	}
}
