package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"testing"
)

func TestInvocationTurnReceiptPersistFailureStaysUncommitted(t *testing.T) {
	s, c, first := dispatchNativeStream(t, nativeCallStream("workspace_read", "c1", `{"path":"x"}`))
	if _, err := s.db.Exec(`CREATE TRIGGER fail_tool_receipt BEFORE UPDATE OF receipt ON studio_tool_calls BEGIN SELECT RAISE(ABORT,'receipt persist failed'); END`); err != nil {
		t.Fatal(err)
	}
	_, err := s.ConsumeInvocationTurn(context.Background(), c.Lane, c.Run, first.Dispatch)
	if err == nil || len(toolWaitReasons(err)) != 1 || toolWaitReasons(err)[0] != string(ToolCodeProcessingUncommitted) {
		t.Fatal(err)
	}
	var raw []byte
	if err = s.db.QueryRow(`SELECT receipt FROM studio_tool_calls WHERE run_id=? ORDER BY call_id LIMIT 1`, c.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var receipt ToolResult
	if json.Unmarshal(raw, &receipt) != nil || receipt.Status != ToolEffectUnknown {
		t.Fatal("failed receipt persistence lost the unknown intent", string(raw))
	}
}

func TestToolGuardFailureIsNotPersistenceFailure(t *testing.T) {
	s, loop, _ := nativeToolsRuntime(t, []string{"workspace.read"})
	m, err := s.Manifest(t.Context(), loop.Lane, loop.Run)
	if err != nil {
		t.Fatal(err)
	}
	claim := &CallExecutionClaim{Project: "project", RunID: "run", Epoch: 1, ClaimToken: "claim"}
	guardErr := errors.New("stale Flow claim")
	ctx := context.WithValue(t.Context(), loopExecutionKey{}, loopExecutionContext{
		claim:    claim,
		validate: func(context.Context) error { return nil },
		guard:    func(context.Context, CallExecutionClaim, func() error) error { return guardErr },
	})
	call := ToolCall{Lane: loop.Lane, Run: m.ID, Invocation: "inv", ID: "read", Tool: "workspace.read", Path: "missing"}
	_, err = s.DispatchTool(ctx, call)
	if got := classifyToolError(err); !errors.Is(err, guardErr) || got.Code != ToolCodeInvestigationRequired || len(toolWaitReasons(err)) != 0 {
		t.Fatal("authority guard failure became persistence recovery", got, err)
	}
	var receipts int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, m.ID).Scan(&receipts); err != nil || receipts != 0 {
		t.Fatal("guard failure created a Tool intent", receipts, err)
	}
}

func TestRejectedToolGuardFailureIsNotPersistenceFailure(t *testing.T) {
	s, loop, _ := nativeToolsRuntime(t, []string{"workspace.read"})
	claim := &CallExecutionClaim{Project: "project", RunID: "run", Epoch: 1, ClaimToken: "claim"}
	guardErr := errors.New("stale rejection owner")
	ctx := context.WithValue(t.Context(), loopExecutionKey{}, loopExecutionContext{
		claim:    claim,
		validate: func(context.Context) error { return nil },
		guard:    func(context.Context, CallExecutionClaim, func() error) error { return guardErr },
	})
	call := ToolCall{Lane: loop.Lane, Run: loop.Run, Invocation: "inv", ID: "bad", Tool: "workspace.read", Path: "missing"}
	_, err := s.recordToolProcessing(ctx, call, "dispatch", processingOutcome(ToolCodeInvalidArgument, call, "dispatch", "bad argument", "", nil))
	if got := classifyToolError(err); !errors.Is(err, guardErr) || got.Code != ToolCodeInvestigationRequired || len(toolWaitReasons(err)) != 0 {
		t.Fatal("rejection guard failure became persistence recovery", got, err)
	}
	var receipts int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, loop.Run).Scan(&receipts); err != nil || receipts != 0 {
		t.Fatal("guarded rejection created a Tool result", receipts, err)
	}
}

func TestRejectedSubmissionGuardFailureIsNotPersistenceFailure(t *testing.T) {
	s, c, first := dispatchNativeStream(t, roleFinalStream(`{"contract":"findings_and_verdict","summary":"reviewed","verdict":"pass","findings":[],"extra":true}`))
	claim := &CallExecutionClaim{Project: "project", RunID: "run", Epoch: 1, ClaimToken: "claim"}
	guardErr := errors.New("stale submission owner")
	ctx := context.WithValue(t.Context(), loopExecutionKey{}, loopExecutionContext{
		claim:    claim,
		validate: func(context.Context) error { return nil },
		guard:    func(context.Context, CallExecutionClaim, func() error) error { return guardErr },
	})
	_, err := s.recordSubmissionProcessing(ctx, c.Lane, c.Run, first.Dispatch, "invocation", "findings_and_verdict", submissionValidation(errors.New("invalid")))
	if got := classifyToolError(err); !errors.Is(err, guardErr) || got.Code != ToolCodeInvestigationRequired || len(toolWaitReasons(err)) != 0 {
		t.Fatal("submission guard failure became persistence recovery", got, err)
	}
	var processing int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE dispatch=? AND kind='submission_processing'`, first.Dispatch).Scan(&processing); err != nil || processing != 0 {
		t.Fatal("guarded rejection created submission processing", processing, err)
	}
}

func TestToolCommitFailureIsPersistenceFailure(t *testing.T) {
	s, loop, _ := nativeToolsRuntime(t, []string{"workspace.read"})
	installDeferredCommitFailure(t, s, `CREATE TRIGGER fail_tool_commit AFTER INSERT ON studio_tool_calls BEGIN INSERT INTO deferred_failure VALUES(1,99); END`)
	call := ToolCall{Lane: loop.Lane, Run: loop.Run, Invocation: "inv", ID: "bad", Tool: "workspace.read", Path: "missing"}
	_, err := s.recordToolProcessing(t.Context(), call, "dispatch", processingOutcome(ToolCodeInvalidArgument, call, "dispatch", "bad argument", "", nil))
	if reasons := toolWaitReasons(err); len(reasons) != 1 || reasons[0] != string(ToolCodeProcessingUncommitted) {
		t.Fatal("Tool commit failure lost its persistence classification", reasons, err)
	}
}

func TestRejectedToolMissingLoopNeedsInvestigation(t *testing.T) {
	s, loop, _ := nativeToolsRuntime(t, []string{"workspace.read"})
	claim := &CallExecutionClaim{Project: "project", RunID: "run", Epoch: 1, ClaimToken: "claim"}
	ctx := context.WithValue(t.Context(), loopExecutionKey{}, loopExecutionContext{claim: claim, validate: func(context.Context) error { return nil }})
	call := ToolCall{Lane: loop.Lane, Run: loop.Run, Invocation: "inv", ID: "bad", Tool: "workspace.read", Path: "missing"}
	_, err := s.recordToolProcessing(ctx, call, "dispatch", processingOutcome(ToolCodeInvalidArgument, call, "dispatch", "bad argument", "", nil))
	requireToolInvestigation(t, err)
}

func TestRejectedToolCorruptReceiptNeedsInvestigation(t *testing.T) {
	s, loop, _ := nativeToolsRuntime(t, []string{"workspace.read"})
	if _, _, err := s.beginLoop(t.Context(), loop); err != nil {
		t.Fatal(err)
	}
	call := ToolCall{Lane: loop.Lane, Run: loop.Run, Invocation: "inv", ID: "bad", Tool: "workspace.read", Path: "missing"}
	raw, _ := json.Marshal(call)
	digest := sha256.Sum256(raw)
	if _, err := s.db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt) VALUES(?,?,?,?)`, call.Run, call.ID, digest[:], []byte(`{"broken"`)); err != nil {
		t.Fatal(err)
	}
	_, err := s.recordToolProcessing(t.Context(), call, "dispatch", processingOutcome(ToolCodeInvalidArgument, call, "dispatch", "bad argument", "", nil))
	requireToolInvestigation(t, err)
}

func TestSubmissionCommitFailureIsPersistenceFailure(t *testing.T) {
	s, c, first := dispatchNativeStream(t, roleFinalStream(`{"contract":"findings_and_verdict","summary":"reviewed","verdict":"pass","findings":[],"extra":true}`))
	installDeferredCommitFailure(t, s, `CREATE TRIGGER fail_submission_commit AFTER INSERT ON studio_http_responses WHEN NEW.kind='submission_processing' BEGIN INSERT INTO deferred_failure VALUES(1,99); END`)
	_, err := s.recordSubmissionProcessing(t.Context(), c.Lane, c.Run, first.Dispatch, "invocation", "findings_and_verdict", submissionValidation(errors.New("invalid")))
	if reasons := toolWaitReasons(err); len(reasons) != 1 || reasons[0] != SubmissionCodeProcessingUncommitted {
		t.Fatal("submission commit failure lost its persistence classification", reasons, err)
	}
}

func installDeferredCommitFailure(t *testing.T, s *Store, trigger string) {
	t.Helper()
	for _, statement := range []string{
		`CREATE TABLE deferred_parent(id INTEGER PRIMARY KEY)`,
		`CREATE TABLE deferred_failure(id INTEGER PRIMARY KEY,parent INTEGER,FOREIGN KEY(parent) REFERENCES deferred_parent(id) DEFERRABLE INITIALLY DEFERRED)`,
		trigger,
	} {
		if _, err := s.db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
}
