package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func TestTokenFormatCorrectionReopen(t *testing.T) {
	for _, fault := range []string{"request", "result", "response"} {
		t.Run(fault, func(t *testing.T) { testTokenFormatCorrection(t, fault) })
	}
}

func TestTokenRequestIdentityCorrection(t *testing.T) {
	s, c, reserve, request := tokenConductorFixture(t)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		assessment := checkpointAssessment(request, tokenCheckpointCase{initial: 100}, 1)
		if calls == 1 {
			assessment.Request = "previous-assessment"
		} else {
			var body struct {
				Input []struct{ Content []struct{ Text string } }
			}
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Error(err)
			}
			found := false
			for _, item := range body.Input {
				for _, content := range item.Content {
					found = found || strings.Contains(content.Text, fmt.Sprintf("Request must equal %q", request.ID))
				}
			}
			if !found {
				t.Error("correction must identify the expected frozen request")
			}
		}
		fmt.Fprint(w, tokenAssessmentStream(assessment))
	}))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	httpExecutor.transport.endpoint = server.URL
	assessment, err := NewAgentExecutor(s, reserve).executeTokenConductor(t.Context(), c, httpExecutor, request)
	if err != nil || calls != 2 || assessment.Request != request.ID {
		t.Fatal("wrong assessment was accepted or correction failed", calls, assessment.Request, err)
	}
}

func TestTokenAuthenticationFailureWaitsForCredentialRepair(t *testing.T) {
	s, c, reserve, request := tokenConductorFixture(t)
	ctx := t.Context()
	observedAccount(t, s, "alternate")
	id, selected, account, evidence := tokenAuthenticationFailureFixture(t, s, c, reserve, request)
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{})
	var err error
	if retried, err := httpExecutor.retryCheckpointModelCall(ctx, c.Lane, c.Run, evidence.Dispatch); err != nil || !retried {
		t.Fatal("missing durable retry disposition", retried, err)
	}
	if _, err = s.prepareTokenCorrection(ctx, c, request.ID, id); !errors.Is(err, ErrAccountUnavailable) || !slices.Contains(selectionFailureReasons(err), "account_authentication_required") {
		t.Fatal("unchanged credential admitted another supervisor request", err)
	}
	disabled, err := s.AccountLifecycle(ctx, AccountLifecycleCommand{Command: "disable-rejected-credential", ID: account.ID, ExpectedRevision: account.Revision, Action: "disable"})
	if err != nil || disabled.Active {
		t.Fatal("credential repair did not disable account", disabled.Active, err)
	}
	correction, err := s.prepareTokenCorrection(ctx, c, request.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	reserve.AuthorizeFailure = func(context.Context, FailureAdmission) error { return nil }
	next, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: correction, Dispatch: correction + "-http"}, reserve)
	if err != nil || next.Binding.Route.Account == selected.Binding.Route.Account {
		t.Fatal("repaired route did not select the alternate account", next.Binding.Route.Account, err)
	}
}

func TestTokenAuthenticationFailureResumesAfterCredentialRepair(t *testing.T) {
	s, c, reserve, request := tokenConductorFixture(t)
	ctx := t.Context()
	id, _, account, evidence := tokenAuthenticationFailureFixture(t, s, c, reserve, request)
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{})
	if retried, err := httpExecutor.retryCheckpointModelCall(ctx, c.Lane, c.Run, evidence.Dispatch); err != nil || !retried {
		t.Fatal("missing durable retry disposition", retried, err)
	}
	grant := fixtureGrant(account.Spec.Name)
	payload, _ := json.Marshal(codexGrantPayload{Access: "fixture-access", Refresh: "fixture-refresh", RefreshedAt: time.Now().Unix()})
	grant.payload = NewCredentialInput(payload)
	repaired, err := s.activateVerifiedGrant(ctx, activationFor(account, "repair-rejected-credential"), grant)
	if err != nil || repaired.CredentialRevision == account.CredentialRevision {
		t.Fatal("credential repair did not replace the rejected credential", err)
	}
	if _, err = s.observeCodex(ctx, repaired, observationClient(t, nil)); err != nil {
		t.Fatal(err)
	}
	correction, err := s.prepareTokenCorrection(ctx, c, request.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	reserve.AuthorizeFailure = func(context.Context, FailureAdmission) error { return nil }
	next, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: correction, Dispatch: correction + "-http"}, reserve)
	if err != nil || next.Binding.Route.Account != string(account.ID) || next.CredentialRevision != repaired.CredentialRevision {
		t.Fatal("repaired credential was not selected", next.Binding.Route.Account, next.CredentialRevision, err)
	}
}

func tokenAuthenticationFailureFixture(t *testing.T, s *Store, c LoopCommand, reserve ReservationPort, request budgetplan.Request) (string, SelectionReceipt, AccountSnapshot, DispatchEvidence) {
	t.Helper()
	ctx := t.Context()
	id := "supervisor-" + request.ID
	selected, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: id, Dispatch: id + "-http"}, reserve)
	if err != nil {
		t.Fatal(err)
	}
	input, err := s.prepareTokenRequest(ctx, c, request, selected, selected.Binding.Invocation)
	if err != nil {
		t.Fatal(err)
	}
	account, err := s.Account(ctx, AccountID(selected.Binding.Route.Account))
	if err != nil {
		t.Fatal(err)
	}
	wire, err := EncodeCodexInvocation(input, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, evidence, err := s.beginOAuthDispatch(ctx, CodexDispatchCommand{Lane: c.Lane, Run: c.Run, Selection: selected.ID, Prepared: account, Request: input}, wire)
	if err != nil {
		t.Fatal(err)
	}
	evidence.Status = http.StatusUnauthorized
	evidence.OAuth.HTTPError = &CodexHTTPError{Type: "authentication_error", Code: "invalid_api_key"}
	if err = s.saveDispatch(ctx, evidence); err != nil {
		t.Fatal(err)
	}
	return id, selected, account, evidence
}

func testTokenFormatCorrection(t *testing.T, fault string) {
	s, c, reserve, request := tokenConductorFixture(t)
	ctx := context.Background()
	table, condition := "studio_token_requests", `NEW.invocation LIKE 'supervisor-format-%'`
	if fault == "result" {
		table, condition = "studio_token_results", "1=1"
	} else if fault == "response" {
		table, condition = "studio_http_responses", `NEW.dispatch LIKE 'supervisor-format-%'`
	}
	installDeferredCommitFailure(t, s, `CREATE TRIGGER format_fault AFTER INSERT ON `+table+` WHEN `+condition+` BEGIN INSERT INTO deferred_failure VALUES(1,99); END`)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			stream := tokenAssessmentStream(checkpointAssessment(request, tokenCheckpointCase{initial: 100}, 1))
			// Valid transport/terminal, invalid application field shape.
			stream = strings.ReplaceAll(stream, `\"Evidence\":[\"task\"]`, `\"Evidence\":[{\"Source\":\"task\"}]`)
			fmt.Fprint(w, stream)
			return
		}
		fmt.Fprint(w, tokenAssessmentStream(checkpointAssessment(request, tokenCheckpointCase{initial: 100}, 1)))
	}))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	httpExecutor.transport.endpoint = server.URL
	_, err := NewAgentExecutor(s, reserve).executeTokenConductor(ctx, c, httpExecutor, request)
	if err == nil {
		t.Fatal("injected persistence failure was not observed")
	}
	if _, err := s.db.Exec(`DROP TRIGGER format_fault`); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	httpExecutor.store = reopened
	a, err := NewAgentExecutor(reopened, reserve).executeTokenConductor(ctx, c, httpExecutor, request)
	if fault == "response" {
		assertUnknownTokenCorrection(t, reopened, calls, err)
		return
	}
	if err != nil || a.Request != request.ID || calls != 2 {
		t.Fatal("format attempt replay changed invocation count", calls, a.Request, err)
	}
	assertTokenCorrectionDurability(t, reopened, c, reserve, httpExecutor, request, a, &calls)
}

func assertUnknownTokenCorrection(t *testing.T, s *Store, calls int, cause error) {
	t.Helper()
	if !errors.Is(cause, ErrRunWaiting) || calls != 2 {
		t.Fatal("unknown correction HTTP intent was resent", calls, cause)
	}
	var corrections, results int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_token_corrections`).Scan(&corrections); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_token_results`).Scan(&results); err != nil || corrections != 1 || results != 0 {
		t.Fatal("unknown correction produced an assessment or another attempt", corrections, results, err)
	}
}

func assertTokenCorrectionDurability(t *testing.T, s *Store, c LoopCommand, reserve ReservationPort, httpExecutor *CodexExecutor, request budgetplan.Request, a budgetplan.Assessment, calls *int) {
	t.Helper()
	ctx := context.Background()
	var corrections, results int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_token_corrections`).Scan(&corrections); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_token_results`).Scan(&results); err != nil || corrections != 1 || results != 1 {
		t.Fatal(corrections, results, err)
	}
	if _, err := budgetplan.Decide(request, a); err != nil {
		t.Fatal(err)
	}
	if _, err := NewAgentExecutor(s, reserve).executeTokenConductor(ctx, c, httpExecutor, request); err != nil || *calls != 2 {
		t.Fatal("cached assessment dispatched again", err)
	}
	if _, err := s.prepareTokenCorrection(ctx, c, request.ID, "unknown-invocation"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("unknown invocation authorized correction", err)
	}
}
