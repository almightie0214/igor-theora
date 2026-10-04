package studio

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestStoppedWorkJournalAuthenticatesEmptyResponseRetry(t *testing.T) {
	for _, damage := range []string{"none", "digest", "missing"} {
		t.Run(damage, func(t *testing.T) {
			s, c, wire, b := stoppedWorkFixture(t, nativeCallStream("workspace_read", "prior", `{"path":"x"}`), "data: {\"type\":\"error\"}\n\n")
			dispatch := string(c.Run) + "-inv-2-http"
			assertStoppedRetryEvidence(t, s, c, dispatch)
			damageStoppedRetry(t, s, c, dispatch, damage)
			m, err := s.Manifest(t.Context(), c.Lane, c.Run)
			if err != nil {
				t.Fatal(err)
			}
			proof, command, _, err := s.stoppedWorkSource(t.Context(), m, b)
			if err != nil {
				t.Fatal(err)
			}
			var before []byte
			if err = s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&before); err != nil {
				t.Fatal(err)
			}
			var budget BudgetSummary
			if err = json.Unmarshal(before, &budget); err != nil || len(budget.ModelRetryCharges) != 1 || publicExecutionBudget(budget).UnknownUsage != 1 {
				t.Fatal("retry charge absent before recovery", err)
			}
			result, calls, err := s.stoppedWorkJournal(t.Context(), m, command)
			if damage != "none" {
				if err == nil {
					t.Fatal("unauthenticated retry accepted", damage)
				}
				return
			}
			if err != nil {
				t.Fatal("authenticated retry lost from stopped journal", err)
			}
			if len(result.Dispatches) != 3 || len(result.Calls) != 2 || len(calls) != 1 || result.InvocationOrdinal != 3 {
				t.Fatal("lost retry ordinal or Tool suffix", result.Dispatches, result.Calls, len(calls), result.InvocationOrdinal)
			}
			if err = s.sealStoppedWork(t.Context(), m, proof, result, calls, b); err != nil {
				t.Fatal(err)
			}
			assertStoppedRetryPreserved(t, s, c, wire, result, before)
		})
	}
}

func TestStoppedWorkRetryIntentUsesCheckpointAuthentication(t *testing.T) {
	s, command, _ := productionRouteFixture(t)
	wire, err := EncodeCodexInvocation(command.Request, command.Mappings, command.Private)
	if err != nil {
		t.Fatal(err)
	}
	_, intent, err := s.beginOAuthDispatch(t.Context(), command, wire)
	if err != nil {
		t.Fatal(err)
	}
	c := LoopCommand{Lane: command.Lane, Run: command.Run}
	if _, _, _, err = s.stoppedResponseCalls(t.Context(), c, intent.Dispatch, nil); err == nil {
		t.Fatal("unsettled intent accepted")
	}
	if retried, err := NewCodexExecutor(s).retryCheckpointModelCall(t.Context(), c.Lane, c.Run, intent.Dispatch); err != nil || !retried {
		t.Fatal(retried, err)
	}
	assertCountOnlyCheckpointRetry(t, s, c, intent.Dispatch)
	for range 2 {
		calls, all, binding, err := s.stoppedResponseCalls(t.Context(), c, intent.Dispatch, nil)
		if err != nil || len(calls) != 0 || len(all) != 0 || binding != (InvocationContextBinding{}) {
			t.Fatal("retry invented response or Tool", calls, all, binding, err)
		}
	}
	damageWorkflowRetryFixture(t, s, c.Run, "digest")
	if _, _, _, err = s.stoppedResponseCalls(t.Context(), c, intent.Dispatch, nil); err == nil {
		t.Fatal("tampered disposition accepted")
	}
}

func assertStoppedRetryEvidence(t *testing.T, s *Store, c LoopCommand, dispatch string) {
	t.Helper()
	var responses, retries int
	if err := s.db.QueryRow(`SELECT (SELECT count(*) FROM studio_http_responses WHERE dispatch=? AND kind='response'),(SELECT count(*) FROM studio_http_responses WHERE dispatch=? AND kind='retry_disposition')`, dispatch, dispatch).Scan(&responses, &retries); err != nil || responses != 1 || retries != 1 {
		t.Fatal("retry fixture", responses, retries, err)
	}
	evidence, err := s.DispatchEvidence(t.Context(), c.Lane, c.Run, dispatch)
	if err != nil || evidence.Status != 200 || evidence.Invocation == nil || evidence.Invocation.NoDispatch || len(evidence.Invocation.Events) != 0 {
		t.Fatal("fixture is not original empty HTTP response", err)
	}

}
func damageStoppedRetry(t *testing.T, s *Store, c LoopCommand, dispatch, damage string) {
	t.Helper()
	if damage == "digest" {
		damageWorkflowRetryFixture(t, s, c.Run, "digest")
	}
	if damage == "missing" {
		relock := temporarilyUnlockCheckpointRecord(t, &checkpointRecoveryFixture{store: s}, "studio_http_responses_no_delete")
		if _, err := s.db.Exec(`DELETE FROM studio_http_responses WHERE dispatch=? AND kind='retry_disposition'`, dispatch); err != nil {
			t.Fatal(err)
		}
		relock()
	}

}
func assertStoppedRetryPreserved(t *testing.T, s *Store, c LoopCommand, wire *stoppedProcessWire, result LoopResult, before []byte) {
	t.Helper()
	var after []byte
	var err error
	if err = s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&after); err != nil || !bytes.Equal(before, after) {
		t.Fatal("retry budget changed", err)
	}
	_, _, response, err := s.invocationTurnEvidence(t.Context(), c.Lane, c.Run, result.Dispatches[2])
	if err != nil {
		t.Fatal(err)
	}
	history, err := s.privateReplayOwned(t.Context(), c.Run, result.Dispatches[2], response)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(history)
	if err != nil {
		t.Fatal(err)
	}
	wire.nextBody = string(raw)
	assertStoppedProcessConsumption(t, s, c, wire)
	if wire.calls != 3 {
		t.Fatal("recovery sent a model call", wire.calls)
	}

}
