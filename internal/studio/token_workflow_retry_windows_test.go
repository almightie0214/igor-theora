package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTokenWorkflowRetriesIncompleteModelWithoutReplayingTool(t *testing.T) {
	s, c, reserve := configuredProductionRoute(t, false, func(c *AdmissionCommand, r *admittedRoute) {
		tokenPolicyFixture(t, c, r)
	})
	ledger := tokenCheckpointLedger{}
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 2},
		AllocationPort: &TokenAllocationPort{Read: ledger.read, Grant: ledger.grant}}
	workers, assessments := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, supervisor := readTokenRequest(r)
		if supervisor {
			assessments++
			fmt.Fprint(w, tokenAssessmentStream(checkpointAssessment(request, tokenCheckpointCase{initial: 1000000, state: "advancing"}, assessments)))
			return
		}
		workers++
		switch workers {
		case 1:
			fmt.Fprint(w, codecStream())
		case 2:
			fmt.Fprint(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"incomplete\",\"status\":\"in_progress\"}}\n\n"+
				"data: {\"type\":\"response.in_progress\",\"response\":{\"id\":\"incomplete\",\"status\":\"in_progress\"}}\n\n"+
				"data: {\"type\":\"error\"}\n\n")
		default:
			fmt.Fprint(w, nativeFinalStream())
		}
	}))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureCallObserver{
		Validate: func(context.Context, CallOperation) error { return nil },
		Settle:   func(context.Context, CallOperation, DispatchEvidence) error { return nil },
	})
	httpExecutor.transport.endpoint = server.URL
	result, err := NewAgentExecutor(s, reserve).ExecuteCodex(t.Context(), command, httpExecutor)
	if err != nil || result.Outcome != "completed" || workers != 3 || assessments != 1 {
		t.Fatalf("workflow blocked after authenticated model retry: outcome=%s workers=%d assessments=%d err=%v", result.Outcome, workers, assessments, err)
	}
	assertWorkflowRetryEvidence(t, s, c, result)
	reopened, err := OpenStore(t.Context(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	httpExecutor.store = reopened
	if _, err = NewAgentExecutor(reopened, reserve).ExecuteCodex(t.Context(), command, httpExecutor); err != nil || workers != 3 {
		t.Fatal("reopen replayed a completed model or Tool effect", workers, err)
	}
}

func assertWorkflowRetryEvidence(t *testing.T, s *Store, c CodexDispatchCommand, result LoopResult) {
	t.Helper()
	if result.Budget == nil || publicExecutionBudget(*result.Budget).UnknownUsage != 1 || len(result.Budget.ModelRetryCharges) != 1 || len(result.Calls) != 1 {
		t.Fatal("retry lost unknown usage, charge, or completed Tool receipt")
	}
	var tools, retries int
	if err := s.db.QueryRow("SELECT (SELECT count(*) FROM studio_tool_calls WHERE run_id=?),"+
		" (SELECT count(*) FROM studio_http_responses r JOIN studio_http_intents i ON i.dispatch=r.dispatch WHERE i.run_id=? AND r.kind='retry_disposition')",
		c.Run, c.Run).Scan(&tools, &retries); err != nil || tools != 1 || retries != 1 {
		t.Fatal("retry duplicated Tool effect or disposition", tools, retries, err)
	}
	public := publicExecutionBudget(*result.Budget)
	if !public.Input.Unknown || !public.Output.Unknown {
		t.Fatal("retry debit became confirmed provider usage")
	}
}

func TestFailureAdmissionAuthenticatesRetryWithoutClearingOtherFences(t *testing.T) {
	for _, damage := range []string{"none", "missing", "digest", "unrelated_effect", "strict_cost"} {
		t.Run(damage, func(t *testing.T) {
			s, c, _ := productionRouteFixture(t)
			wire, err := EncodeCodexInvocation(c.Request, c.Mappings, c.Private)
			if err != nil {
				t.Fatal(err)
			}
			selected, intent, err := s.beginOAuthDispatch(t.Context(), c, wire)
			if err != nil {
				t.Fatal(err)
			}
			if damage != "missing" {
				if retried, err := NewCodexExecutor(s).retryCheckpointModelCall(t.Context(), c.Lane, c.Run, intent.Dispatch); err != nil || !retried {
					t.Fatal("owner did not record retry disposition", retried, err)
				}
			}
			damageWorkflowRetryFixture(t, s, c.Run, damage)
			next := SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: "next-worker", Dispatch: "next-worker-http"}
			err = s.checkFailureAdmission(t.Context(), next, selected.Binding.Route, selected.CredentialRevision)
			if damage == "none" && err != nil {
				t.Fatal("authenticated local retry rejected", err)
			}
			if damage != "none" && err == nil {
				t.Fatal("retry bypassed an independent fence", damage)
			}
		})
	}
}

func damageWorkflowRetryFixture(t *testing.T, s *Store, run AgentRunID, damage string) {
	t.Helper()
	if damage == "digest" {
		relock := temporarilyUnlockCheckpointRecord(t, &checkpointRecoveryFixture{store: s}, "studio_http_responses_no_update")
		defer relock()
		if _, err := s.db.Exec("UPDATE studio_http_responses SET digest=zeroblob(32) WHERE kind='retry_disposition'"); err != nil {
			t.Fatal(err)
		}
		return
	}
	if damage == "none" || damage == "missing" {
		return
	}
	var raw []byte
	var budget BudgetSummary
	if err := s.db.QueryRow("SELECT summary FROM studio_budget_accounts WHERE head=?", run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &budget); err != nil {
		t.Fatal(err)
	}
	switch damage {
	case "unrelated_effect":
		budget.UnsettledEffects = append(budget.UnsettledEffects, "unrelated-tool")
	case "strict_cost":
		budget.Limits.CostMicros = &BudgetLimit{Value: 1000000}
	}
	if err := s.recordBudget(t.Context(), run, budget); err != nil {
		t.Fatal(err)
	}
}
