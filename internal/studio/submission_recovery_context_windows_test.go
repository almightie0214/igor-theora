package studio

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func submissionRecoveryWorkerFixture(t *testing.T, recovery bool) (*Store, LoopCommand, ExecutionAuthority, WorktreeReceipt) {
	t.Helper()
	var workspace WorktreeReceipt
	s, c, _ := submissionContinuationFixture(t, recovery, func(a *AdmissionCommand) {
		wc, lease := worktreeFixture(t)
		q := a.Origin.WorkExecution
		wc.Origin = WorktreeOrigin{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: q.WorkUnit, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
		var err error
		workspace, err = AllocateWorktree(t.Context(), wc, lease)
		if err != nil {
			t.Fatal(err)
		}
		a.Execution.Workspace = workspace.Path
		a.Budget.Allocation, a.Budget.Supervisor = nil, nil
		var crew map[string]any
		if err := json.Unmarshal([]byte(a.Crew.content), &crew); err != nil {
			t.Fatal(err)
		}
		crew["Route"] = admittedRoute{Provider: "openai", Model: "observed-alias", Protocol: CodexProtocol, Effort: "high", Tier: "priority", RequiredCapabilities: []Capability{Text, NativeTools}}
		crew["Tools"] = []string{"workspace.read", "source.read"}
		raw, _ := json.Marshal(crew)
		a.Crew, err = CaptureCrewMaterial(raw, sha256.Sum256(raw))
		if err != nil {
			t.Fatal(err)
		}
	})
	observedAccount(t, s, "submission-worker")
	if _, err := s.PublishRotation(t.Context(), PolicyCaller{"admin", true}, RotationCommand{Command: "submission-worker", Provider: "openai", Mode: RotationSequential}); err != nil {
		t.Fatal(err)
	}
	port := ExecutionAuthority{}
	recoveryClaimFixture(t, s, &c, &port)
	c.Progress = ProgressPolicy{Revision: "submission-worker", WindowSteps: 10}
	return s, c, port, workspace
}

func TestSubmissionRecoveryWorkerReceivesContractAndCorrectsInventory(t *testing.T) {
	s, c, port, workspace := submissionRecoveryWorkerFixture(t, true)
	candidateWrite(t, workspace.Path, ".gitignore", "private/\n")
	if err := os.Mkdir(filepath.Join(workspace.Path, "private"), 0700); err != nil {
		t.Fatal(err)
	}
	candidateWrite(t, workspace.Path, "private/SENSITIVE_IGNORED_NAME", "PRIVATE_IGNORED_BYTES")
	candidateWrite(t, workspace.Path, "required.go", "package required\n")
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		assertSubmissionRecoveryWorkerContext(t, raw)
		output := LoopOutput{Contract: "implementation_result", Summary: "current submission"}
		switch calls {
		case 1: // Missing scope is corrected before workspace inspection.
		case 2:
			if issue := submissionWorkerCorrection(t, raw); issue.Path != "$.submitted_paths" {
				t.Error("missing scope was not corrected")
			}
			output.SubmittedPaths = []string{".gitignore"}
		case 3:
			if issue := submissionWorkerCorrection(t, raw); issue.Path != "$.submitted_paths" || !strings.Contains(issue.Reason, "omitted") {
				t.Error("required new source omission was not corrected")
			}
			output.SubmittedPaths = []string{".gitignore", "required.go"}
		case 4:
			issue := submissionWorkerCorrection(t, raw)
			if issue.Path != "$.excluded_inventory" {
				t.Error("owner inventory correction missing")
			}
			if err := json.Unmarshal([]byte(issue.Expected), &output.ExcludedInventory); err != nil {
				t.Error(err)
			}
			output.SubmittedPaths = []string{".gitignore", "required.go"}
			if output.ExcludedInventory == nil || output.ExcludedInventory.Count != 1 {
				t.Error("worker did not obtain opaque acknowledgment through normal correction")
			}
		default:
			http.Error(w, "unexpected repeat", 500)
			return
		}
		body, _ := json.Marshal(output)
		fmt.Fprint(w, roleFinalStream(string(body)))
	}))
	t.Cleanup(server.Close)
	executor := newTestCodexExecutor(s, fixtureCallObserver{})
	executor.transport.endpoint = server.URL
	result, err := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), c, executor)
	if err != nil || result.Outcome != "completed" || calls != 4 || result.Output == nil || result.Output.ExcludedInventory == nil {
		t.Fatal("normal submission/correction failed", result.Outcome, calls, err)
	}
	var corrections int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE kind='submission_processing'`).Scan(&corrections); err != nil || corrections != 3 {
		t.Fatal("inventory correction was not durable", corrections, err)
	}
	if _, err := validateSubmissionScope(t.Context(), workspace, result.Output); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(filepath.Join(workspace.Path, "private/SENSITIVE_IGNORED_NAME")); err != nil || string(raw) != "PRIVATE_IGNORED_BYTES" {
		t.Fatal("excluded material changed", err)
	}
	_, err = s.toolSource(t.Context(), ToolCall{Lane: c.Lane, Run: c.Run, Source: "input:submission_recovery", Limit: 1900})
	if outcome := classifyToolError(err); outcome == nil || outcome.Code.NextAction() != "correct_arguments" {
		t.Fatal("missing input must require argument correction without new authority", err)
	}
}

func submissionWorkerCorrection(t *testing.T, raw []byte) SubmissionIssue {
	t.Helper()
	var request struct {
		Input []struct{ Content []struct{ Text string } }
	}
	if err := json.Unmarshal(raw, &request); err != nil {
		t.Error(err)
		return SubmissionIssue{}
	}
	for i := len(request.Input) - 1; i >= 0; i-- {
		for _, content := range request.Input[i].Content {
			_, issues, found := strings.Cut(content.Text, "Issues: ")
			if !found {
				continue
			}
			var correction []SubmissionIssue
			if err := json.Unmarshal([]byte(issues), &correction); err != nil || len(correction) != 1 {
				t.Error("exact owner submission correction missing", err)
				return SubmissionIssue{}
			}
			return correction[0]
		}
	}
	t.Error("worker did not receive durable owner correction")
	return SubmissionIssue{}
}

func assertSubmissionRecoveryWorkerContext(t *testing.T, raw []byte) {
	t.Helper()
	var request struct {
		Instructions string
		Input        []struct {
			Role    string
			Content []struct{ Text string }
		}
	}
	if err := json.Unmarshal(raw, &request); err != nil {
		t.Error(err)
		return
	}
	found := false
	for _, item := range request.Input {
		for _, content := range item.Content {
			if !strings.Contains(content.Text, `"SubmissionContract":`) {
				continue
			}
			found = item.Role == "user" && strings.Contains(content.Text, "submitted_paths") && strings.Contains(content.Text, "excluded_inventory") && strings.Contains(content.Text, "count") && strings.Contains(content.Text, "digest") && strings.Contains(content.Text, "correction")
		}
	}
	if !found || strings.Contains(request.Instructions, `"SubmissionContract":`) {
		t.Error("worker lacks protected submission contract/correction procedure as user data")
	}
	for _, forbidden := range []string{"input:submission_recovery", "SENSITIVE_IGNORED_NAME", "PRIVATE_IGNORED_BYTES"} {
		if strings.Contains(string(raw), forbidden) {
			t.Error("unavailable handle or excluded data reached worker")
		}
	}
}

func TestSubmissionRecoveryContextWithRetainedTaskBase(t *testing.T) {
	s, c, _, _ := submissionRecoveryWorkerFixture(t, false)
	selected, _, err := s.SelectCall(t.Context(), SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: "retained-base", Dispatch: "retained-base-http"})
	if err != nil {
		t.Fatal(err)
	}
	request, err := s.ComposeCodexRequest(t.Context(), c.Lane, c.Run, selected, CodexRequestInput{Content: []InvocationContent{{ID: "protected-context-1", Kind: "text", Role: "user", Text: "retained original task base"}}})
	if err != nil {
		t.Fatal(err)
	}
	request.Content = append(request.Content, InvocationContent{ID: "retireable", Kind: "text", Role: "assistant", Text: strings.Repeat("old progress ", 1000)})
	command := InvocationContextCommand{Lane: c.Lane, Run: c.Run, Request: request, Checkpoint: "retained checkpoint", RemainingWork: "current submission correction"}
	for range 2 {
		view, err := s.ComposeInvocationContext(t.Context(), command)
		if err != nil || view.State != "ready" {
			t.Fatal("retained base blocked current recovery context", view.State, err)
		}
		wire, err := EncodeCodexInvocation(*view.Invocation, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		assertSubmissionRecoveryWorkerContext(t, wire.Body)
		id := "protected-context-submission-contract-" + string(c.Run)
		if countContentID(view.Invocation.Content, id) != 1 {
			t.Fatal("recovery guidance duplicated on resume")
		}
		for _, item := range view.Invocation.Content {
			if item.ID == id && (!contextPagingItemProtected(item) || !protectedRetrievalAnchor(item.ID)) {
				t.Fatal("recovery guidance can be retired")
			}
		}
		command.Previous, command.Request = view.ID, *view.Invocation
		command.Request.Instructions = nil
		for i := range command.Request.Content {
			if command.Request.Content[i].ID == "retireable" {
				command.Request.Content[i].Text = "private inspection completed"
			}
		}
	}
}

func TestSubmissionContractFreshWorkerWithEmptyContext(t *testing.T) {
	s, c, _, _ := submissionRecoveryWorkerFixture(t, false)
	m, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	q := *m.Admission.Origin.WorkExecution
	q.RunID += "-fresh"
	q.SessionPurpose, q.ContextKey = "implement:fresh", "implement:fresh"
	q.ContinuationRun, q.ContextSourceRun, q.WorkspaceSourceRun, q.AccountingSourceRun = "", "", "", ""
	crew, err := CaptureCrewMaterial(m.Admission.Crew, sha256.Sum256(m.Admission.Crew))
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := admitSessionFixture(s, t.Context(), AdmissionCommand{Lane: c.Lane, Origin: ExecutionOrigin{Kind: OriginWorkExecution, WorkExecution: &q}, Crew: crew, Execution: m.Admission.Execution, ContextView: "fresh", Budget: m.Admission.Budget})
	if err != nil {
		t.Fatal(err)
	}
	c.Run = fresh.ID
	port := ExecutionAuthority{}
	recoveryClaimFixture(t, s, &c, &port)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		assertSubmissionRecoveryWorkerContext(t, raw)
		if strings.Contains(string(raw), `\"SubmissionRecovery\":`) {
			t.Error("ordinary submission invented recovery provenance")
		}
		fmt.Fprint(w, roleFinalStream(`{"contract":"implementation_result","summary":"no changes","submitted_paths":[]}`))
	}))
	t.Cleanup(server.Close)
	executor := newTestCodexExecutor(s, fixtureCallObserver{})
	executor.transport.endpoint = server.URL
	result, err := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), c, executor)
	if err != nil || result.Outcome != "completed" || calls != 1 {
		t.Fatal("fresh empty-history worker lacks current contract", result.Outcome, calls, err)
	}
}

func TestSubmissionContractSurvivesOwnerPaging(t *testing.T) {
	s, c, port, _ := submissionRecoveryWorkerFixture(t, false)
	loop, request, wire := initialPagingTestRequest(t, s, CodexDispatchCommand{Lane: c.Lane, Run: c.Run}, port)
	usable := int64(estimateCodexInput(request, wire) - 100)
	recordPagingTestCatalog(t, s, request.RouteRevision, "submission-paging", usable-1, pagingTestWindow(t, usable))
	request.RouteRevision = "submission-paging"
	view, err := s.ComposeInvocationContext(t.Context(), InvocationContextCommand{Lane: c.Lane, Run: c.Run, Request: request, Checkpoint: "paging", RemainingWork: "submit"})
	if err != nil || view.State != "parked" || view.Reason != string(ContextCapacityExceeded) {
		t.Fatal("fixture did not require owner paging", view.State, view.Reason, err)
	}
	executor := newTestCodexExecutor(s, fixtureCallObserver{})
	paged, err := NewAgentExecutor(s, port).pageCodexPreparation(t.Context(), loop, executor)
	if err != nil || paged.State != "ready" || paged.PagingGeneration != 1 {
		t.Fatal("contract prevented legitimate paging", paged.State, paged.PagingGeneration, err)
	}
	encoded, err := EncodeCodexInvocation(*paged.Invocation, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertSubmissionRecoveryWorkerContext(t, encoded.Body)
	if countContentID(paged.Invocation.Content, "protected-context-submission-contract-"+string(c.Run)) != 1 {
		t.Fatal("owner paging retired or duplicated current contract")
	}
}

func submissionFixerWorkerFixture(t *testing.T) (*Store, LoopCommand, ExecutionAuthority, WorktreeReceipt) {
	t.Helper()
	s, fix, _, _ := fixFixture(t, "isolated_fixer")
	assignment := fix.Request.Material.Inputs["assignment"]
	var assigned FixAssignmentMaterial
	if err := json.Unmarshal(assignment.Payload, &assigned); err != nil {
		t.Fatal(err)
	}
	assigned.Mode = "isolated_fixer"
	assignment.Payload, _ = json.Marshal(assigned)
	assignment.Digest = sha256.Sum256(assignment.Payload)
	fix.Request.Material.Inputs["assignment"] = assignment
	observedAccount(t, s, "submission-fixer")
	if _, err := s.PublishRotation(t.Context(), PolicyCaller{"admin", true}, RotationCommand{Command: "submission-fixer", Provider: "openai", Mode: RotationSequential}); err != nil {
		t.Fatal(err)
	}
	var material map[string]any
	if err := json.Unmarshal([]byte(fix.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	material["Route"] = admittedRoute{Provider: "openai", Model: "observed-alias", Protocol: CodexProtocol, Effort: "high", Tier: "priority", RequiredCapabilities: []Capability{Text, NativeTools}}
	material["Tools"] = []string{"workspace.read"}
	material["Role"].(map[string]any)["Output"] = "revised_artifact"
	raw, _ := json.Marshal(material)
	var err error
	fix.Crew, err = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	fix.Execution.Workspace = checkpointFixerWorkspace(t, fix.Request)
	m, err := s.AdmitFix(t.Context(), fix)
	if err != nil {
		t.Fatal(err)
	}
	c := LoopCommand{Lane: m.Admission.Lane, Run: m.ID, Progress: ProgressPolicy{Revision: "submission-fixer", WindowSteps: 10}}
	port := ExecutionAuthority{}
	recoveryClaimFixture(t, s, &c, &port)
	workspace, err := s.WorkSessionWorkspace(t.Context(), m)
	if err != nil {
		t.Fatal(err)
	}
	return s, c, port, workspace
}

func TestSubmissionContractFixerPreservesRequiredDispositions(t *testing.T) {
	s, c, port, workspace := submissionFixerWorkerFixture(t)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		assertSubmissionRecoveryWorkerContext(t, raw)
		if !strings.Contains(string(raw), "dispositions") {
			t.Error("Fixer contract guidance omitted finding coverage")
		}
		output := LoopOutput{Contract: "revised_artifact", Summary: "verified finding", SubmittedPaths: []string{"x"}}
		if calls == 2 {
			if issue := submissionWorkerCorrection(t, raw); issue.Path != "$.dispositions" {
				t.Error("current submission contract bypassed required finding coverage")
			}
			output.Dispositions = []FindingDisposition{{Finding: "f", Status: "applied", Evidence: "fixture source correction verified"}}
		}
		if calls > 2 {
			http.Error(w, "unexpected repeat", 500)
			return
		}
		body, _ := json.Marshal(output)
		fmt.Fprint(w, roleFinalStream(string(body)))
	}))
	t.Cleanup(server.Close)
	executor := newTestCodexExecutor(s, fixtureCallObserver{})
	executor.transport.endpoint = server.URL
	result, err := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), c, executor)
	if err != nil || result.Outcome != "completed" || calls != 2 || result.Output == nil || len(result.Output.Dispositions) != 1 {
		t.Fatal("Fixer finding coverage changed", result.Outcome, calls, err)
	}
	if _, err := validateSubmissionScope(t.Context(), workspace, result.Output); err != nil {
		t.Fatal(err)
	}
}

func TestSubmissionContractContextPreservesRoleAndProjectionIdentity(t *testing.T) {
	manifest := RunManifest{ID: "worker"}
	for _, contract := range []string{"implementation_result", "revised_artifact", "findings_and_verdict"} {
		request := InvocationRequest{OutputContract: contract, Instructions: []string{"frozen role"}}
		if err := appendSubmissionContractContext(&request, manifest); err != nil {
			t.Fatal(err)
		}
		if len(request.Instructions) != 1 || request.Instructions[0] != "frozen role" || request.OutputContract != contract || len(request.Tools) != 0 {
			t.Fatal("submission guidance changed Role or Tool authority")
		}
		if contract == "findings_and_verdict" {
			if len(request.Content) != 0 {
				t.Fatal("Reviewer received implementation scope requirements")
			}
			continue
		}
		before := request.Content[0].Text
		if err := appendSubmissionContractContext(&request, manifest); err != nil || len(request.Content) != 1 || request.Content[0].Text != before {
			t.Fatal("unchanged current projection was duplicated", err)
		}
		request.Content[0].Text = "caller supplied submission guidance"
		if err := appendSubmissionContractContext(&request, manifest); err != ErrConflict {
			t.Fatal("forged current projection accepted", err)
		}
	}
}

// Historical prepared requests may have missing or obsolete guidance. Recovery
// preserves their exact request and enriches only the next call.
func TestSubmissionContractSameRunPreparedReplayAndNewCall(t *testing.T) {
	for _, historical := range []string{"absent", "obsolete"} {
		t.Run(historical, func(t *testing.T) { submissionContractPreparedReplay(t, historical) })
	}
}

func submissionContractPreparedReplay(t *testing.T, kind string) {
	t.Helper()
	s, c, port, _ := submissionRecoveryWorkerFixture(t, false)
	loop, view := historicalSubmissionContext(t, s, c, port, kind)
	historical := cloneInvocationRequest(*view.Invocation)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		assertSubmissionRecoveryWorkerContext(t, raw)
		fmt.Fprint(w, roleFinalStream(`{"contract":"implementation_result","summary":"no changes","submitted_paths":[]}`))
	}))
	t.Cleanup(server.Close)
	executor := newTestCodexExecutor(s, fixtureCallObserver{})
	executor.transport.endpoint = server.URL
	composer := codexCallComposer{agent: NewAgentExecutor(s, port), http: executor, command: loop, view: view, recovering: true}
	restored := cloneInvocationRequest(historical)
	if err := composer.prepare(t.Context(), &restored); err != nil || !reflect.DeepEqual(restored, historical) {
		t.Fatal("durable prepared request changed during recovery", err)
	}
	restored.ID = fmt.Sprintf("%s-inv-2", c.Run)
	if kind == "obsolete" {
		forged := cloneInvocationRequest(restored)
		for i := range forged.Content {
			if strings.HasPrefix(forged.Content[i].ID, "protected-context-submission-contract-") {
				forged.Content[i].Text = "caller forged old guidance"
			}
		}
		if err := composer.prepare(t.Context(), &forged); err != ErrConflict {
			t.Fatal("new call refreshed unauthenticated contract collision", err)
		}
	}
	if err := composer.prepare(t.Context(), &restored); err != nil {
		t.Fatal("new call preparation failed", err)
	}
	assertSingleCurrentSubmissionContract(t, restored, RunManifest{ID: c.Run})
	if !reflect.DeepEqual(restored, *composer.view.Invocation) || composer.view.Previous != view.ID {
		t.Fatal("current contract was not bound to the exact next context")
	}
	old, err := s.ContextView(t.Context(), c.Lane, c.Run, view.ID)
	if err != nil || !reflect.DeepEqual(*old.Invocation, historical) || old.EnvelopeDigest != view.EnvelopeDigest {
		t.Fatal("new call rewrote immutable historical request", err)
	}
	if _, err = composer.dispatch(t.Context(), restored); err != nil {
		t.Fatal(err)
	}
}

// Retain an authenticated historical request so replay tests exercise the real
// prepared-request path without modifying the saved bytes during execution.
func historicalSubmissionContext(t *testing.T, s *Store, c LoopCommand, port ExecutionAuthority, kind string) (LoopCommand, ContextView) {
	t.Helper()
	loop, request, _ := initialPagingTestRequest(t, s, CodexDispatchCommand{Lane: c.Lane, Run: c.Run}, port)
	view, err := s.ComposeInvocationContext(t.Context(), InvocationContextCommand{Lane: c.Lane, Run: c.Run, Request: request, Checkpoint: "historical", RemainingWork: "submit"})
	if err != nil || view.State != "ready" {
		t.Fatal(view.State, err)
	}
	historical := cloneInvocationRequest(*view.Invocation)
	if kind == "absent" {
		historical.Content = slices.DeleteFunc(historical.Content, func(item InvocationContent) bool {
			return strings.HasPrefix(item.ID, "protected-context-submission-contract-")
		})
	} else {
		for i := range historical.Content {
			if strings.HasPrefix(historical.Content[i].ID, "protected-context-submission-contract-") {
				historical.Content[i].Text = `{"SubmissionContract":{"Procedure":"obsolete compiled rule"}}`
			}
		}
		historical.Content = append(historical.Content, InvocationContent{ID: "protected-context-submission-contract-earlier-run", Kind: "text", Role: "user", Text: "obsolete ancestor procedure"})
	}
	wire, err := EncodeCodexInvocation(historical, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	view.Previous, view.ID = view.ID, ""
	view.Invocation, view.CommonDigest, view.EnvelopeDigest = &historical, &wire.CommonDigest, wire.WireDigest
	if err = s.transaction(t.Context(), func(tx *sql.Tx) error {
		if err := saveContextView(t.Context(), tx, &view); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE studio_context_heads SET view_id=? WHERE run_id=?`, view.ID, c.Run)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	loop, err = s.bindCodexLoop(t.Context(), loop, view)
	if err != nil {
		t.Fatal(err)
	}
	return loop, view
}
