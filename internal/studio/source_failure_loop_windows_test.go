package studio

import (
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
)

// The same native loop must consume a failed read, request a corrected range,
// and finish. These interruption points exercise the ordinary Tool writer and
// checkpoint replay, not a recovery-specific receipt or a replacement runner.
func TestLoopProjectSourceFailureContinues(t *testing.T) {
	for _, boundary := range []string{"none", "before-intent", "before-receipt", "after-receipt"} {
		t.Run(boundary, func(t *testing.T) {
			s, c, port := nativeToolsRuntime(t, []string{"source.read"})
			current := recoveryClaimFixture(t, s, &c, &port)
			source := indexProjectSource(t, s, ProjectSourceCommand{Project: c.Lane.Room.Project, Command: "source", Kind: "document", Lineage: "source", Revision: sha256.Sum256([]byte("r1")), Projection: []byte("source body"), ProjectReadable: true, Available: true})
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				raw, _ := io.ReadAll(r.Body)
				switch calls {
				case 1:
					fmt.Fprint(w, nativeCallStream("source_read", "bad-range", fmt.Sprintf(`{"source":%q,"offset":0,"limit":1600}`, source.Source)))
				case 2:
					want := ProjectSourceNotAvailable
					if boundary == "before-receipt" {
						want = "tool_interrupted"
					}
					if !strings.Contains(string(raw), want) {
						t.Error("durable failure missing from next native request")
					}
					fmt.Fprint(w, nativeCallStream("source_read", "corrected-range", fmt.Sprintf(`{"source":%q,"offset":0,"limit":6}`, source.Source)))
				case 3:
					if !strings.Contains(string(raw), `delivered_digest`) || !strings.Contains(string(raw), `function_call_output`) {
						t.Error("corrected read not consumed")
					}
					fmt.Fprint(w, nativeFinalStream())
				default:
					t.Error("unexpected duplicate model call", calls)
					fmt.Fprint(w, nativeFinalStream())
				}
			}))
			defer server.Close()
			executor := NewCodexExecutor(s)
			executor.transport.endpoint = server.URL
			s = reopenInterruptedSourceLoop(t, s, &c, port, current, executor, &calls, boundary)
			result, err := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), c, executor)
			if err != nil || result.Outcome != "completed" || calls != 3 {
				t.Fatalf("source correction: calls=%d outcome=%s wait=%v error=%v", calls, result.Outcome, result.WaitReasons, err)
			}
			if boundary == "before-receipt" {
				assertSourceCallCounts(t, s, c.Run, 0, 1, 1)
			} else {
				assertSourceCallCounts(t, s, c.Run, 1, 1)
			}
			if _, err = NewAgentExecutor(s, port).ExecuteCodex(t.Context(), c, executor); err != nil || calls != 3 {
				t.Fatal("completed replay dispatched", calls, err)
			}
			if boundary == "before-receipt" {
				assertSourceCallCounts(t, s, c.Run, 0, 1, 1)
			} else {
				assertSourceCallCounts(t, s, c.Run, 1, 1)
			}
		})
	}
}

func reopenInterruptedSourceLoop(t *testing.T, s *Store, c *LoopCommand, port ExecutionAuthority, current *CallExecutionClaim, executor *CodexExecutor, calls *int, boundary string) *Store {
	t.Helper()
	trigger := ""
	if boundary == "before-intent" {
		trigger = `CREATE TRIGGER interrupt_source BEFORE INSERT ON studio_tool_calls BEGIN SELECT RAISE(ABORT,'before intent'); END`
	}
	if boundary == "before-receipt" {
		trigger = `CREATE TRIGGER interrupt_source BEFORE UPDATE OF receipt ON studio_tool_calls BEGIN SELECT RAISE(ABORT,'before receipt'); END`
	}
	if boundary == "after-receipt" {
		trigger = `CREATE TRIGGER interrupt_source BEFORE INSERT ON studio_progress BEGIN SELECT RAISE(ABORT,'after receipt before cursor'); END`
	}
	if trigger != "" {
		if _, err := s.db.Exec(trigger); err != nil {
			t.Fatal(err)
		}
		first, err := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), *c, executor)
		if !errors.Is(err, ErrRunWaiting) || *calls != 1 || (boundary == "before-intent" && first.Progress.Step != 0) {
			t.Fatalf("interruption: calls=%d progress=%d outcome=%s error=%v", *calls, first.Progress.Step, first.Outcome, err)
		}
		want := 0
		if boundary == "after-receipt" {
			want = 1
		}
		unknown := 0
		if boundary == "before-receipt" {
			unknown = 1
		}
		assertSourceCallCounts(t, s, c.Run, want, 0, unknown)
		if _, err = s.db.Exec(`DROP TRIGGER interrupt_source`); err != nil {
			t.Fatal(err)
		}
		nextRecoveryClaim(c, current)
		s.Shutdown()
		reopened, err := OpenStore(t.Context(), s.db)
		if err != nil {
			t.Fatal(err)
		}
		s, executor.store = reopened, reopened
	}
	return s
}

func assertSourceCallCounts(t *testing.T, s *Store, run AgentRunID, failed, succeeded int, unknown ...int) {
	t.Helper()
	wantUnknown := 0
	if len(unknown) > 0 {
		wantUnknown = unknown[0]
	}
	var gotFailed, gotSucceeded, total int
	if err := s.db.QueryRow(`SELECT count(*),coalesce(sum(json_extract(receipt,'$.Status')='failed'),0),coalesce(sum(json_extract(receipt,'$.Status')='succeeded'),0) FROM studio_tool_calls WHERE run_id=?`, run).Scan(&total, &gotFailed, &gotSucceeded); err != nil || gotFailed != failed || gotSucceeded != succeeded || total != failed+succeeded+wantUnknown {
		t.Fatalf("source receipts: total=%d failed=%d succeeded=%d error=%v", total, gotFailed, gotSucceeded, err)
	}
}

func TestProjectSourceReceiptPersistenceFailure(t *testing.T) {
	s, c, port := nativeToolsRuntime(t, []string{"source.read"})
	recoveryClaimFixture(t, s, &c, &port)
	source := indexProjectSource(t, s, ProjectSourceCommand{Project: c.Lane.Room.Project, Command: "source", Kind: "document", Lineage: "source", Revision: sha256.Sum256([]byte("r1")), Projection: []byte("source body"), ProjectReadable: true, Available: true})
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, nativeCallStream("source_read", "bad-range", fmt.Sprintf(`{"source":%q,"offset":0,"limit":1600}`, source.Source)))
	}))
	defer server.Close()
	executor := NewCodexExecutor(s)
	executor.transport.endpoint = server.URL
	if _, err := s.db.Exec(`CREATE TRIGGER fail_source_receipt BEFORE UPDATE OF receipt ON studio_tool_calls BEGIN SELECT RAISE(ABORT,'receipt persist failed'); END`); err != nil {
		t.Fatal(err)
	}
	result, err := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), c, executor)
	if !errors.Is(err, ErrRunWaiting) || calls != 1 || result.Progress.Step != 0 {
		t.Fatalf("persist failure advanced: calls=%d progress=%d result=%s err=%v", calls, result.Progress.Step, result.Outcome, err)
	}
	var raw []byte
	if err = s.db.QueryRow(`SELECT receipt FROM studio_tool_calls WHERE run_id=?`, c.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var receipt ToolResult
	if err = json.Unmarshal(raw, &receipt); err != nil || receipt.Status != ToolEffectUnknown {
		t.Fatal("lost uncommitted intent", string(raw), err)
	}
	if len(result.WaitReasons) != 1 || result.WaitReasons[0] != string(ToolCodeProcessingUncommitted) {
		t.Fatal("misclassified failure", result.WaitReasons)
	}
}

func TestProjectSourceFailureFencesBeforeIntent(t *testing.T) {
	s, c := sourceReadObservationFixture(t)
	c.Limit = 1600
	claim := &CallExecutionClaim{Project: "p", RunID: "run", Epoch: 1, ClaimToken: "claim"}
	denied := errors.New("stale source caller")
	ctx := context.WithValue(t.Context(), loopExecutionKey{}, loopExecutionContext{claim: claim, validate: func(context.Context) error { return nil }, guard: func(context.Context, CallExecutionClaim, func() error) error { return denied }})
	if _, err := s.DispatchTool(ctx, c); !errors.Is(err, denied) {
		t.Fatalf("missing current owner fence: %v", err)
	}
	assertSourceCallCounts(t, s, c.Run, 0, 0)
}
