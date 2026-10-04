package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

type checkpointRecoveryFixture struct {
	store    *Store
	command  LoopCommand
	port     ExecutionAuthority
	claim    *CallExecutionClaim
	executor *CodexExecutor
	sends    int
}

func newCheckpointRecoveryFixture(t *testing.T) *checkpointRecoveryFixture {
	t.Helper()
	s, c, port := productionRouteSetup(t, false)
	f := &checkpointRecoveryFixture{store: s, port: port}
	f.command = LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "recovery", WindowSteps: 10}}
	f.claim = recoveryClaimFixture(t, s, &f.command, &f.port)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		f.sends++
		if f.sends <= 4 {
			fmt.Fprint(w, codecStream())
			return
		}
		fmt.Fprint(w, nativeFinalStream())
	}))
	t.Cleanup(server.Close)
	f.executor = NewCodexExecutor(s)
	f.executor.transport.endpoint = server.URL
	return f
}

func checkpointBeforeFourthTool(t *testing.T) *checkpointRecoveryFixture {
	t.Helper()
	f := newCheckpointRecoveryFixture(t)
	if _, err := f.store.db.Exec(`CREATE TRIGGER interrupt_fourth_tool BEFORE INSERT ON studio_tool_calls WHEN (SELECT count(*) FROM studio_tool_calls WHERE run_id=NEW.run_id)=3 BEGIN SELECT RAISE(ABORT,'interrupt before fourth Tool'); END`); err != nil {
		t.Fatal(err)
	}
	r, err := NewAgentExecutor(f.store, f.port).ExecuteCodex(t.Context(), f.command, f.executor)
	if !errors.Is(err, ErrRunWaiting) || f.sends != 4 || r.Progress.Step != 3 {
		t.Fatalf("response-before-Tool interruption: sends=%d step=%d outcome=%s err=%v", f.sends, r.Progress.Step, r.Outcome, err)
	}
	if _, err := f.store.db.Exec(`DROP TRIGGER interrupt_fourth_tool`); err != nil {
		t.Fatal(err)
	}
	assertCheckpointJournalCounts(t, f, 4, 3)
	return f
}

func (f *checkpointRecoveryFixture) reopen(t *testing.T) {
	t.Helper()
	var sequence int
	var database, path string
	if err := f.store.db.QueryRow(`PRAGMA database_list`).Scan(&sequence, &database, &path); err != nil || database != "main" || path == "" {
		t.Fatal("checkpoint fixture has no durable database path", database, path, err)
	}
	f.store.Shutdown()
	if err := f.store.db.Close(); err != nil {
		t.Fatal(err)
	}
	nextRecoveryClaim(&f.command, f.claim)
	_, s := openJournal(t, path)
	f.store, f.executor.store = s, s
}

func assertCheckpointJournalCounts(t *testing.T, f *checkpointRecoveryFixture, models, tools int) {
	t.Helper()
	for _, check := range []struct {
		query string
		want  int
	}{
		{`SELECT count(*) FROM studio_http_intents WHERE json_extract(owner,'$.Studio.AgentRun')=?`, models},
		{`SELECT count(*) FROM studio_http_responses WHERE kind='response' AND dispatch IN (SELECT dispatch FROM studio_http_intents WHERE json_extract(owner,'$.Studio.AgentRun')=?)`, models},
		{`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, tools},
	} {
		var got int
		if err := f.store.db.QueryRow(check.query, f.command.Run).Scan(&got); err != nil || got != check.want {
			t.Fatalf("journal count: got=%d want=%d query=%s err=%v", got, check.want, check.query, err)
		}
	}
}

func assertCheckpointRecoveryCompletes(t *testing.T, f *checkpointRecoveryFixture) {
	t.Helper()
	var raw []byte
	if err := f.store.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, f.command.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var previous BudgetSummary
	if err := json.Unmarshal(raw, &previous); err != nil || len(previous.InvocationMeters) == 0 {
		t.Fatal("checkpoint lacks prior charged invocation evidence", err)
	}
	f.reopen(t)
	r, err := NewAgentExecutor(f.store, f.port).ExecuteCodex(t.Context(), f.command, f.executor)
	if err != nil || r.Outcome != "completed" || f.sends != 5 || r.Progress.Step != 5 || len(r.Calls) != 4 {
		t.Fatalf("checkpoint recovery: sends=%d tools=%d step=%d outcome=%s err=%v", f.sends, len(r.Calls), r.Progress.Step, r.Outcome, err)
	}
	assertCheckpointJournalCounts(t, f, 5, 4)
	assertCheckpointMeterPreserved(t, previous, r.Budget)
	if _, err := NewAgentExecutor(f.store, f.port).ExecuteCodex(t.Context(), f.command, f.executor); err != nil || f.sends != 5 {
		t.Fatal("completed recovery repeated a model effect", f.sends, err)
	}
	assertCheckpointJournalCounts(t, f, 5, 4)
}

func assertCheckpointMeterPreserved(t *testing.T, previous BudgetSummary, current *BudgetSummary) {
	t.Helper()
	if current == nil || current.Identity != previous.Identity || len(current.InvocationMeters) != 5 {
		t.Fatal("same loop changed its account or lost charges", current)
	}
	for _, old := range previous.InvocationMeters {
		found := false
		for _, next := range current.InvocationMeters {
			if reflect.DeepEqual(old, next) {
				found = true
			}
		}
		if !found {
			t.Fatal("same loop replaced prior usage evidence", old.Invocation)
		}
	}
}

func checkpointBeforeFourthSelection(t *testing.T) *checkpointRecoveryFixture {
	t.Helper()
	f := newCheckpointRecoveryFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	guard := f.port.Guard
	interrupted := false
	f.port.Guard = func(ctx context.Context, claim CallExecutionClaim, apply func() error) error {
		err := guard(ctx, claim, apply)
		if err != nil || interrupted {
			return err
		}
		var selected, sent int
		id := string(f.command.Run) + "-inv-4"
		if err := f.store.db.QueryRow(`SELECT (SELECT count(*) FROM studio_selections WHERE json_extract(owner,'$.Studio.AgentRun')=? AND invocation=?),(SELECT count(*) FROM studio_http_intents WHERE json_extract(owner,'$.Studio.AgentRun')=? AND dispatch=?)`, f.command.Run, id, f.command.Run, id+"-http").Scan(&selected, &sent); err != nil {
			return err
		}
		if selected == 1 && sent == 0 {
			interrupted = true
			cancel()
		}
		return nil
	}
	r, err := NewAgentExecutor(f.store, f.port).ExecuteCodex(ctx, f.command, f.executor)
	if !interrupted || !errors.Is(err, ErrRunWaiting) || f.sends != 3 || r.Progress.Step != 3 {
		t.Fatalf("prepared selection interruption: selected=%v sends=%d step=%d err=%v", interrupted, f.sends, r.Progress.Step, err)
	}
	assertCheckpointJournalCounts(t, f, 3, 3)
	return f
}

func TestLoopCheckpointResumeAfterSelectionWithoutSend(t *testing.T) {
	f := checkpointBeforeFourthSelection(t)
	assertCheckpointRecoveryCompletes(t, f)
}

func TestLoopCheckpointResumeAfterResponseBeforeTool(t *testing.T) {
	f := checkpointBeforeFourthTool(t)
	first, err := f.store.DispatchEvidence(t.Context(), f.command.Lane, f.command.Run, string(f.command.Run)+"-inv-1-http")
	if err != nil {
		t.Fatal(err)
	}
	// Ordinary response consumption keeps the current/active-work-successor fence.
	// Completed checkpoint restoration alone may authenticate the older ancestor.
	if _, err = f.store.consumeInvocationResponse(t.Context(), f.command, first.Invocation.Request, first.Dispatch); !errors.Is(err, ErrConflict) {
		t.Fatal("historical response gained fresh consumption authority", err)
	}
	assertCheckpointJournalCounts(t, f, 4, 3)
	assertCheckpointRecoveryCompletes(t, f)
}

func TestLoopCheckpointAuthenticatesRetriedIntentWithoutResponse(t *testing.T) {
	s, command, _ := productionRouteFixture(t)
	ctx := t.Context()
	wire, err := EncodeCodexInvocation(command.Request, command.Mappings, command.Private)
	if err != nil {
		t.Fatal(err)
	}
	_, intent, err := s.beginOAuthDispatch(ctx, command, wire)
	if err != nil {
		t.Fatal(err)
	}
	c := LoopCommand{Lane: command.Lane, Run: command.Run}
	if _, _, err := s.completedCheckpointTurn(ctx, c, intent.Dispatch, nil); !errors.Is(err, ErrConflict) {
		t.Fatal("unsettled intent was counted as a completed checkpoint turn", err)
	}
	if retried, err := NewCodexExecutor(s).retryCheckpointModelCall(ctx, c.Lane, c.Run, intent.Dispatch); err != nil || !retried {
		t.Fatal("intent-only checkpoint retry", retried, err)
	}
	for range 2 {
		assertCountOnlyCheckpointRetry(t, s, c, intent.Dispatch)
	}
	var responses, retries, tools int
	if err := s.db.QueryRow(`SELECT (SELECT count(*) FROM studio_http_responses WHERE dispatch=? AND kind='response'),(SELECT count(*) FROM studio_http_responses WHERE dispatch=? AND kind='retry_disposition'),(SELECT count(*) FROM studio_tool_calls WHERE run_id=?)`, intent.Dispatch, intent.Dispatch, c.Run).Scan(&responses, &retries, &tools); err != nil || responses != 0 || retries != 1 || tools != 0 {
		t.Fatal("count-only retry restoration wrote effects", responses, retries, tools, err)
	}
	f := &checkpointRecoveryFixture{store: s}
	relock := temporarilyUnlockCheckpointRecord(t, f, "studio_http_responses_no_update")
	if _, err := s.db.Exec(`UPDATE studio_http_responses SET digest=zeroblob(32) WHERE dispatch=? AND kind='retry_disposition'`, intent.Dispatch); err != nil {
		t.Fatal(err)
	}
	relock()
	if _, _, err := s.completedCheckpointTurn(ctx, c, intent.Dispatch, nil); !errors.Is(err, ErrConflict) {
		t.Fatal("corrupt retry disposition restored", err)
	}
}

func assertCountOnlyCheckpointRetry(t *testing.T, s *Store, c LoopCommand, dispatch string) {
	t.Helper()
	turn, present, err := s.completedCheckpointTurn(t.Context(), c, dispatch, nil)
	if err != nil || !present || len(turn.Content) != 0 || len(turn.calls) != 0 || turn.Output != nil {
		t.Fatal("authenticated retry disposition was not a count-only checkpoint turn", present, err)
	}
}

func TestLoopCheckpointRejectsDamagedRecoveryEvidence(t *testing.T) {
	for _, damage := range []string{"progress_digest", "response_digest", "response_request", "reservation", "context_ancestor", "paging", "tool_unknown"} {
		t.Run(damage, func(t *testing.T) {
			f := checkpointBeforeFourthTool(t)
			damageCheckpointRecoveryFixture(t, f, damage)
			f.reopen(t)
			r, err := NewAgentExecutor(f.store, f.port).ExecuteCodex(t.Context(), f.command, f.executor)
			if !errors.Is(err, ErrConflict) || f.sends != 4 || r.Outcome == "completed" {
				t.Fatalf("damaged checkpoint admitted: damage=%s sends=%d outcome=%s err=%v", damage, f.sends, r.Outcome, err)
			}
			assertCheckpointJournalCounts(t, f, 4, 3)
		})
	}
}

func damageCheckpointRecoveryFixture(t *testing.T, f *checkpointRecoveryFixture, damage string) {
	t.Helper()
	dispatch := string(f.command.Run) + "-inv-1-http"
	var query string
	var args []any
	if damage == "response_digest" || damage == "response_request" {
		defer temporarilyUnlockCheckpointRecord(t, f, "studio_http_responses_no_update")()
	}
	if damage == "reservation" {
		defer temporarilyUnlockCheckpointRecord(t, f, "studio_call_operations_no_update")()
	}
	switch damage {
	case "progress_digest":
		query, args = `UPDATE studio_loops SET checkpoint_digest=X'00' WHERE run_id=?`, []any{f.command.Run}
	case "response_digest":
		query, args = `UPDATE studio_http_responses SET digest=zeroblob(32) WHERE dispatch=? AND kind='response'`, []any{dispatch}
	case "response_request":
		raw := tamperedCheckpointResponseRequest(t, f, dispatch)
		query, args = `UPDATE studio_http_responses SET evidence=?,digest=? WHERE dispatch=? AND kind='response'`, []any{raw, responseDigest(raw), dispatch}
	case "reservation":
		query, args = `UPDATE studio_call_operations SET receipt=json_set(receipt,'$.Binding.Epoch',99) WHERE selection IN (SELECT id FROM studio_selections WHERE json_extract(owner,'$.Studio.AgentRun')=? AND invocation=?)`, []any{f.command.Run, string(f.command.Run) + "-inv-1"}
	case "context_ancestor":
		query, args = `UPDATE studio_context_views SET evidence=json_set(evidence,'$.Previous','') WHERE run_id=? AND view_id=(SELECT view_id FROM studio_context_heads WHERE run_id=?)`, []any{f.command.Run, f.command.Run}
	case "paging":
		query, args = `UPDATE studio_context_views SET evidence=json_set(evidence,'$.PagingGeneration',2) WHERE run_id=? AND view_id=(SELECT view_id FROM studio_context_heads WHERE run_id=?)`, []any{f.command.Run, f.command.Run}
	case "tool_unknown":
		query, args = `UPDATE studio_tool_calls SET receipt=json_set(receipt,'$.Status','effect_unknown') WHERE run_id=? AND json_extract(receipt,'$.Invocation')=?`, []any{f.command.Run, string(f.command.Run) + "-inv-1"}
	}
	result, err := f.store.db.Exec(query, args...)
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := result.RowsAffected(); err != nil || changed != 1 {
		t.Fatal("damage fixture did not mutate one original", damage, changed, err)
	}
}

func tamperedCheckpointResponseRequest(t *testing.T, f *checkpointRecoveryFixture, dispatch string) []byte {
	t.Helper()
	var raw []byte
	if err := f.store.db.QueryRow(`SELECT evidence FROM studio_http_responses WHERE dispatch=? AND kind='response'`, dispatch).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var out DispatchEvidence
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	out.Invocation.Request.Instructions = append(out.Invocation.Request.Instructions, "tampered protected instruction")
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func temporarilyUnlockCheckpointRecord(t *testing.T, f *checkpointRecoveryFixture, trigger string) func() {
	t.Helper()
	var original string
	if err := f.store.db.QueryRow(`SELECT sql FROM sqlite_master WHERE type='trigger' AND name=?`, trigger).Scan(&original); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.db.Exec(`DROP TRIGGER ` + trigger); err != nil {
		t.Fatal(err)
	}
	// Damage one isolated fixture original, then restore the declared schema before
	// reopening. This models corrupted bytes rather than a missing-schema failure.
	return func() {
		if _, err := f.store.db.Exec(original); err != nil {
			t.Fatal(err)
		}
	}
}

func acquiredCheckpointRecovery(t *testing.T, f *checkpointRecoveryFixture) (context.Context, LoopCommand) {
	t.Helper()
	f.reopen(t)
	c := f.command
	c.CodexComposition, c.cursor = true, new(int64)
	if found, err := f.store.acquireLoop(t.Context(), c); err != nil || !found {
		t.Fatal("acquire interrupted checkpoint", found, err)
	}
	return NewAgentExecutor(f.store, f.port).loopContext(t.Context(), c), c
}

func TestLoopCheckpointRestoreRejectsClaimAndCursorLoss(t *testing.T) {
	f := checkpointBeforeFourthTool(t)
	ctx, c := acquiredCheckpointRecovery(t, f)
	if _, _, found, err := f.store.restoreLoopCheckpoint(ctx, c, &LoopResult{}); err != nil || !found {
		t.Fatal("valid checkpoint did not restore", found, err)
	}
	wrongClaim := *c.Claim
	wrongClaim.ClaimToken += "-stale"
	stale := c
	stale.Claim = &wrongClaim
	if _, _, _, err := f.store.restoreLoopCheckpoint(ctx, stale, &LoopResult{}); !errors.Is(err, ErrConflict) {
		t.Fatal("checkpoint restore ignored owner loss", err)
	}
	*c.cursor++
	if _, _, _, err := f.store.restoreLoopCheckpoint(ctx, c, &LoopResult{}); !errors.Is(err, ErrConflict) {
		t.Fatal("checkpoint restore ignored cursor loss", err)
	}
	assertCheckpointJournalCounts(t, f, 4, 3)
}

func TestLoopCheckpointRejectsInvalidProgressBoundary(t *testing.T) {
	for _, damage := range []string{"missing_final_dispatch", "zero_invocations", "foreign_invocation", "mismatched_step"} {
		t.Run(damage, func(t *testing.T) {
			f := checkpointBeforeFourthSelection(t)
			ctx, c := acquiredCheckpointRecovery(t, f)
			var raw []byte
			if err := f.store.db.QueryRow(`SELECT checkpoint FROM studio_progress WHERE run_id=? AND step=3`, c.Run).Scan(&raw); err != nil {
				t.Fatal(err)
			}
			var checkpoint ProgressCheckpoint
			if err := json.Unmarshal(raw, &checkpoint); err != nil {
				t.Fatal(err)
			}
			switch damage {
			case "missing_final_dispatch":
				checkpoint.Invocation = string(c.Run) + "-inv-4"
			case "zero_invocations":
				checkpoint.Invocations = 0
			case "foreign_invocation":
				checkpoint.Invocation = "foreign-inv-3"
			case "mismatched_step":
				checkpoint.Step = 2
			}
			raw, err := json.Marshal(checkpoint)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.store.db.Exec(`UPDATE studio_progress SET checkpoint=? WHERE run_id=? AND step=3`, raw, c.Run); err != nil {
				t.Fatal(err)
			}
			if _, _, _, err := f.store.restoreLoopCheckpoint(ctx, c, &LoopResult{}); !errors.Is(err, ErrConflict) {
				t.Fatal("invalid progress boundary restored", damage, err)
			}
		})
	}
}

func TestLoopCheckpointRejectedRestorePreservesCallerResult(t *testing.T) {
	f := checkpointBeforeFourthTool(t)
	ctx, c := acquiredCheckpointRecovery(t, f)
	relock := temporarilyUnlockCheckpointRecord(t, f, "studio_http_responses_no_update")
	if _, err := f.store.db.Exec(`UPDATE studio_http_responses SET digest=zeroblob(32) WHERE dispatch=? AND kind='response'`, string(c.Run)+"-inv-3-http"); err != nil {
		t.Fatal(err)
	}
	relock()
	before := LoopResult{Run: c.Run, Dispatches: []string{"original-dispatch"}, Calls: []string{"original-call"}, ContextView: "original-context"}
	r := before
	if _, _, _, err := f.store.restoreLoopCheckpoint(ctx, c, &r); !errors.Is(err, ErrConflict) {
		t.Fatal("corrupt third response restored", err)
	}
	if !reflect.DeepEqual(r, before) {
		t.Fatal("rejected restore partially replaced caller result", r)
	}
}

func TestLoopEmptyBoundaryPreservesCheckpointPointer(t *testing.T) {
	f := checkpointBeforeFourthTool(t)
	ctx, c := acquiredCheckpointRecovery(t, f)
	var before, after string
	var beforeDigest, afterDigest []byte
	if err := f.store.db.QueryRow(`SELECT checkpoint,checkpoint_digest FROM studio_loops WHERE run_id=?`, c.Run).Scan(&before, &beforeDigest); err != nil || before == "" {
		t.Fatal("missing original pointer", before, err)
	}
	if err := f.store.recordLoopBoundary(ctx, c, &LoopResult{}, "dispatch"); err != nil {
		t.Fatal(err)
	}
	if err := f.store.db.QueryRow(`SELECT checkpoint,checkpoint_digest FROM studio_loops WHERE run_id=?`, c.Run).Scan(&after, &afterDigest); err != nil || before != after || !bytes.Equal(beforeDigest, afterDigest) {
		t.Fatal("empty boundary erased original checkpoint", before, after, err)
	}
	if _, _, found, err := f.store.restoreLoopCheckpoint(ctx, c, &LoopResult{}); err != nil || !found {
		t.Fatal("empty boundary invalidated checkpoint", found, err)
	}
}
