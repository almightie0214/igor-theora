package studio

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func TestTokenAssessmentExcludesAccountingOnlyHistory(t *testing.T) {
	s, c, _, request := tokenConductorFixture(t)
	for _, source := range []AgentRunID{"accounting-only", c.Run} {
		assessment := budgetplan.Assessment{Request: string(source), Plan: string(source), Correction: "correct " + string(source)}
		raw, _ := json.Marshal(assessment)
		if _, err := s.db.Exec(`INSERT INTO studio_token_assessments VALUES(?,?,?,?,?,?)`, string(source), request.Observation.Account, source, "inv-"+string(source), []byte(`{}`), []byte(`{}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`INSERT INTO studio_token_results VALUES(?,?)`, string(source), raw); err != nil {
			t.Fatal(err)
		}
	}
	request.Allocation.Position++
	request.ID = request.Identity()
	got, err := s.prepareTokenAssessment(t.Context(), c, request)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.History) != 1 || got.History[0].Request != string(c.Run) {
		t.Fatalf("accounting-only history became current instruction: %+v", got.History)
	}
	replay, err := s.prepareTokenAssessment(t.Context(), c, request)
	if err != nil || !reflect.DeepEqual(replay, got) {
		t.Fatal("assessment replay changed", err)
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM studio_token_results`).Scan(&count); err != nil || count != 2 {
		t.Fatal("history journal changed", count, err)
	}
}

func TestTokenCheckExcludesAccountingOnlyCorrection(t *testing.T) {
	s, c, _, request := tokenConductorFixture(t)
	request.Allocation = budgetplan.Allocation{Position: 1, Total: 100, SourceRun: "accounting-only", Plan: "old plan", Correction: "old correction"}
	request.ID = request.Identity()
	input := InvocationRequest{}
	if _, err := NewAgentExecutor(s, ExecutionAuthority{}).applyTokenCheck(t.Context(), c, &input, &LoopResult{}, request); err != nil {
		t.Fatal(err)
	}
	if len(input.Content) != 0 {
		t.Fatalf("old correction entered fresh worker: %+v", input.Content)
	}
	request.Allocation.SourceRun = string(c.Run)
	request.Allocation.Plan, request.Allocation.Correction = "current plan", "current correction"
	request.Allocation.Position++
	request.ID = request.Identity()
	if _, err := NewAgentExecutor(s, ExecutionAuthority{}).applyTokenCheck(t.Context(), c, &input, &LoopResult{}, request); err != nil {
		t.Fatal(err)
	}
	if len(input.Content) != 1 {
		t.Fatal("same-run correction lost", input.Content)
	}
}

func TestTokenWorkEvidenceScopesResultsAndTools(t *testing.T) {
	s, c, _, _ := tokenConductorFixture(t)
	m, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	samples := tokenScopeSamples(t, s, c.Run)
	var work tokenWorkEvidence
	err = s.transaction(t.Context(), func(tx *sql.Tx) error {
		_, err := tokenWorkContext(t.Context(), tx, m.Admission, samples, &work)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(work.Results) != 1 || work.Results[0].Content[0].Text != string(c.Run) || len(work.ToolResults) != 1 || work.ToolResults[0].Run != c.Run {
		t.Fatal("accounting-only results became work", work.Results, work.ToolResults)
	}
	if len(samples) != 2 {
		t.Fatal("usage samples were filtered")
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM studio_http_responses`).Scan(&count); err != nil || count != 2 {
		t.Fatal("original responses changed", count, err)
	}
}

func TestTokenWorkScopeKeepsContinuationAndStopsAtFreshAdmission(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "scope.sqlite"))
	c := manifestFixture(t, s)
	first, loop := admitWorkflowBudgetLoop(t, s, c)
	settleAccountingPerspective(t, s, first, loop, 17)
	continued := admitAccountingPerspective(t, s, c, first, first, "continued", false)
	verifyTokenScope(t, s, continued, []AgentRunID{continued.ID, first.ID})
	second, _, err := s.beginLoop(t.Context(), LoopCommand{Run: continued.ID, Lane: c.Lane})
	if err != nil {
		t.Fatal(err)
	}
	settleAccountingPerspective(t, s, continued, second, 31)
	fresh := admitAccountingPerspective(t, s, c, first, continued, "fresh", true)
	verifyTokenScope(t, s, fresh, []AgentRunID{fresh.ID})
	third, _, err := s.beginLoop(t.Context(), LoopCommand{Run: fresh.ID, Lane: c.Lane})
	if err != nil {
		t.Fatal(err)
	}
	settleAccountingPerspective(t, s, fresh, third, 47)
	resumed := admitAccountingPerspective(t, s, c, first, fresh, "fresh-resumed", false)
	verifyTokenScope(t, s, resumed, []AgentRunID{resumed.ID, fresh.ID})
}

func verifyTokenScope(t *testing.T, s *Store, m RunManifest, want []AgentRunID) {
	t.Helper()
	err := s.transaction(t.Context(), func(tx *sql.Tx) error {
		got, err := admittedWorkRuns(t.Context(), tx, m.Admission)
		if err != nil {
			return err
		}
		if len(got) != len(want) {
			t.Fatalf("scope=%v want=%v", got, want)
		}
		for _, run := range want {
			if !got[run] {
				t.Fatalf("missing scoped run %s", run)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range want {
		allocation := budgetplan.Allocation{SourceRun: string(source), Event: "current-assessment", Submission: "current-submission", Decision: "repeated_error", Plan: "remaining current work", Correction: "current correction", Recovery: "current recovery", Position: 15, Total: 29050000}
		projected, err := s.workTokenAllocation(t.Context(), m.ID, allocation)
		if err != nil || !reflect.DeepEqual(projected, allocation) {
			t.Fatal("scoped current or continuation decision was cleared", projected, err)
		}
	}
}

func TestTokenSupervisorProjectsScopedInstructionsAndKeepsReceipt(t *testing.T) {
	s, c, _, request := tokenConductorFixture(t)
	request.Observation.Used = new(uint64(29046327))
	request.Observation.Samples = []budgetplan.Sample{{Invocation: "earlier-worker", Input: 12000, Output: 3000}}
	request.Allocation = budgetplan.Allocation{Position: 14, Total: 29030514, SourceRun: "accounting-only", Event: "prior-assessment", Submission: "prior-submission", Decision: "recovery_required", Plan: "old plan", Correction: "old correction", Recovery: "old recovery"}
	request.ID = request.Identity()
	request, err := s.prepareTokenAssessment(t.Context(), c, request)
	if err != nil {
		t.Fatal(err)
	}
	logical := "supervisor-" + request.ID
	selected, _, err := s.SelectCall(t.Context(), SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: logical, Dispatch: logical + "-http"})
	if err != nil {
		t.Fatal(err)
	}
	input, err := s.prepareTokenRequest(t.Context(), c, request, selected, logical)
	if err != nil {
		t.Fatal(err)
	}
	var projected budgetplan.Request
	if err = json.Unmarshal([]byte(input.Content[0].Text), &projected); err != nil {
		t.Fatal(err)
	}
	expected := request
	expected.Allocation = budgetplan.Allocation{Position: request.Allocation.Position, Total: request.Allocation.Total, Policy: request.Allocation.Policy}
	if !reflect.DeepEqual(projected, expected) {
		t.Fatal("supervisor received accounting-only instructions", projected)
	}
	var raw []byte
	if err = s.db.QueryRow(`SELECT request FROM studio_token_assessments WHERE event=?`, request.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var stored budgetplan.Request
	if err = json.Unmarshal(raw, &stored); err != nil || !reflect.DeepEqual(stored, request) {
		t.Fatal("authoritative allocation changed", err)
	}
	replay, err := s.prepareTokenRequest(t.Context(), c, request, selected, logical)
	if err != nil || !reflect.DeepEqual(replay, input) {
		t.Fatal("wire replay changed", err)
	}
}

func tokenScopeSamples(t *testing.T, s *Store, run AgentRunID) []budgetplan.Sample {
	t.Helper()
	samples := []budgetplan.Sample{}
	for i, source := range []AgentRunID{"accounting-only", run} {
		invocation := "scope-" + string(source)
		call := InvocationToolCall{ID: invocation + "-tool", Invocation: invocation, Name: "workspace.read"}
		result := InvocationResult{Content: []InvocationContent{{Kind: "text", Role: "assistant", Text: string(source)}, {Call: &call}}}
		dispatch := DispatchEvidence{Dispatch: invocation, Operation: CallOperation{Binding: CallBinding{AgentRun: string(source)}}, Invocation: &InvocationDispatchEvidence{Result: result}}
		raw, _ := json.Marshal(dispatch)
		if _, err := s.db.Exec(`INSERT INTO studio_selections VALUES(?,(SELECT json_object('Kind','studio','Project',project,'Studio',json_object('AgentRun',run_id,'Execution',json_extract(admission,'$.Origin.WorkExecution.RunID'),'Epoch',json_extract(admission,'$.Origin.WorkExecution.Epoch'),'ClaimToken',json_extract(admission,'$.Origin.WorkExecution.ClaimToken'))) FROM studio_runs WHERE run_id=?),?,?,'scope-fixture',1,?,?,?,0)`, invocation, source, invocation, invocation, i, []byte(`{}`), []byte(`{}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`INSERT INTO studio_http_intents VALUES(?,(SELECT json_object('Kind','studio','Project',project,'Studio',json_object('AgentRun',run_id,'Execution',json_extract(admission,'$.Origin.WorkExecution.RunID'),'Epoch',json_extract(admission,'$.Origin.WorkExecution.Epoch'),'ClaimToken',json_extract(admission,'$.Origin.WorkExecution.ClaimToken'))) FROM studio_runs WHERE run_id=?),?,?)`, invocation, source, invocation, []byte(`{}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`INSERT INTO studio_http_responses VALUES((SELECT selection FROM studio_http_intents WHERE dispatch=?1),?1,'response',1,'response',?,?)`, invocation, raw, make([]byte, 32)); err != nil {
			t.Fatal(err)
		}
		receipt, _ := json.Marshal(ToolResult{Run: source, Invocation: invocation, Call: call.ID, Status: ToolSucceeded, Output: []byte(string(source))})
		if source == run {
			if _, err := s.db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt) VALUES(?,?,?,?)`, source, call.ID, make([]byte, 32), receipt); err != nil {
				t.Fatal(err)
			}
		}
		samples = append(samples, budgetplan.Sample{Invocation: invocation, Input: 3, Output: 7})
	}
	return samples
}
