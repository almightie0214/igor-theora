//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type takeoverWire struct {
	base             http.RoundTripper
	entered, release chan struct{}
	failFirst        bool
	calls            atomic.Int32
}

func (w *takeoverWire) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.String() != studio.CodexProfile().Endpoint {
		return w.base.RoundTrip(r)
	}
	call := w.calls.Add(1)
	io.Copy(io.Discard, r.Body)
	r.Body.Close()
	if w.release != nil && call == 1 {
		close(w.entered)
		<-w.release
	}
	status, body := 200, productionStream(false)
	if w.failFirst && call == 1 {
		status, body = 429, `{"error":{"code":"insufficient_quota"}}`
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func takeoverRuntime(t *testing.T) (*bridgeRuntime, AgentBinding, *time.Time, *takeoverWire, studio.AccountID) {
	t.Helper()
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })
	now := time.Now()
	rt.root.flow, err = flow.Open(ctx, rt.database)
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.root.flow.Initialize(ctx, flow.RuntimePolicy{Capacity: 2, LeaseDuration: time.Second, Now: func() time.Time { return now }}); err != nil {
		t.Fatal(err)
	}
	wire := &takeoverWire{base: newProductionWireFixture(t)}
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: wire})
	account, catalog := fixtureOperatorAccount(t, rt, "takeover")
	binding := fixtureProductionBinding(t, rt, []studio.AccountSnapshot{account}, []studio.CodexObservations{catalog})
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	publishProductionNodes(t, rt)
	return rt, binding, &now, wire, account.ID
}

func admitTakeoverRun(t *testing.T, rt *bridgeRuntime, b AgentBinding) (flow.ExecutionRequest, studio.RunManifest, studio.LoopCommand) {
	t.Helper()
	q := harnessClaim(t, rt.root.flow, "takeover-initial")
	m, err := rt.agents.admit(context.Background(), q, b)
	if err != nil {
		t.Fatal(err)
	}
	claim := studio.CallExecutionClaim{Project: string(q.Project), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	return q, m, studio.LoopCommand{Lane: m.Admission.Lane, Run: m.ID, Progress: b.Progress, Claim: &claim}
}

func transferTakeoverRun(t *testing.T, rt *bridgeRuntime, now *time.Time, old flow.ExecutionRequest, c *studio.LoopCommand) flow.ExecutionRequest {
	t.Helper()
	*now = now.Add(2 * time.Second)
	q := harnessClaim(t, rt.root.flow, "takeover-next")
	if q.RunID != old.RunID || q.ClaimToken == old.ClaimToken {
		t.Fatal("logical execution replaced")
	}
	c.Claim = &studio.CallExecutionClaim{Project: string(q.Project), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	return q
}

func TestTakeoverFencesLateWriterBeforeStudioAcquisition(t *testing.T) {
	rt, b, now, wire, _ := takeoverRuntime(t)
	q, _, c := admitTakeoverRun(t, rt, b)
	old := c
	wire.entered, wire.release = make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := rt.agents.executor.ExecuteCodex(context.Background(), old, rt.agents.codex)
		done <- err
	}()
	select {
	case <-wire.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("no HTTP intent")
	}
	var cursor int64
	if err := rt.database.QueryRow(`SELECT cursor FROM studio_loops WHERE run_id=?`, c.Run).Scan(&cursor); err != nil {
		t.Fatal(err)
	}
	transferTakeoverRun(t, rt, now, q, &c)
	close(wire.release)
	if err := <-done; err == nil {
		t.Fatal("stale executor completed")
	}
	assertNoStaleLoopWrite(t, rt, c.Run, cursor)
	r, err := rt.agents.executor.ExecuteCodex(context.Background(), c, rt.agents.codex)
	if err != nil || r.Outcome != "completed" || wire.calls.Load() != 1 {
		t.Fatal("successor did not consume original response", r.Outcome, err)
	}
}

func assertNoStaleLoopWrite(t *testing.T, rt *bridgeRuntime, run studio.AgentRunID, wantCursor int64) {
	t.Helper()
	var cursor int64
	var result []byte
	if err := rt.database.QueryRow(`SELECT cursor,result FROM studio_loops WHERE run_id=?`, run).Scan(&cursor, &result); err != nil {
		t.Fatal(err)
	}
	if cursor != wantCursor || len(result) != 0 {
		t.Fatal("stale cursor/terminal write")
	}
	var progress, responses int
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_progress WHERE run_id=?`, run).Scan(&progress); err != nil {
		t.Fatal(err)
	}
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_http_responses`).Scan(&responses); err != nil {
		t.Fatal(err)
	}
	if progress != 0 || responses != 1 {
		t.Fatal("late evidence or stale progress handling", progress, responses)
	}
}

func TestFailureContinuationUsesTakeoverClaimAtSelectionAndWire(t *testing.T) {
	rt, b, now, wire, account := takeoverRuntime(t)
	q, _, c := admitTakeoverRun(t, rt, b)
	old := c
	wire.failFirst = true
	if _, err := rt.agents.executor.ExecuteCodex(context.Background(), c, rt.agents.codex); !errors.Is(err, studio.ErrRunWaiting) {
		t.Fatal(err)
	}
	settleProviderQuotaFixture(t, rt)
	if _, err := rt.agents.store.ObserveCodex(context.Background(), account); err != nil {
		t.Fatal(err)
	}
	newClaim := transferTakeoverRun(t, rt, now, q, &c)
	r, err := rt.agents.executor.ExecuteCodex(context.Background(), c, rt.agents.codex)
	if err != nil || r.Outcome != "completed" || wire.calls.Load() != 2 {
		t.Fatal(r.Outcome, err)
	}
	var raw []byte
	if err := rt.database.QueryRow(`SELECT receipt FROM studio_selections ORDER BY rowid DESC LIMIT 1`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var selected studio.SelectionReceipt
	if err := json.Unmarshal(raw, &selected); err != nil {
		t.Fatal(err)
	}
	if selected.Binding.ClaimToken != newClaim.ClaimToken {
		t.Fatal("next invocation retained obsolete execution claim")
	}
	if _, err := rt.agents.executor.ExecuteCodex(context.Background(), old, rt.agents.codex); err == nil {
		t.Fatal("old executor admitted")
	}
}

func TestSelectionReservationCrashUsesCurrentClaimWithoutRebinding(t *testing.T) {
	for _, committed := range []bool{false, true} {
		t.Run(map[bool]string{false: "before-flow-commit", true: "after-flow-commit"}[committed], func(t *testing.T) { testReservationTakeover(t, committed) })
	}
}

func testReservationTakeover(t *testing.T, committed bool) {
	t.Helper()
	rt, b, now, wire, _ := takeoverRuntime(t)
	q, _, c := admitTakeoverRun(t, rt, b)
	port := selectionReservationPort(rt.root.flow)
	reserve, blocked := port.Reserve, true
	port.Reserve = func(ctx context.Context, b studio.CallBinding, claim studio.CallExecutionClaim) (studio.ReservationResult, error) {
		if blocked {
			if committed {
				if _, err := reserve(ctx, b, claim); err != nil {
					return studio.ReservationResult{}, err
				}
			}
			return studio.ReservationResult{}, errors.New("injected reservation reply loss")
		}
		return reserve(ctx, b, claim)
	}
	executor := studio.NewAgentExecutor(rt.agents.store, port)
	if _, err := executor.ExecuteCodex(context.Background(), c, rt.agents.codex); !errors.Is(err, studio.ErrRunWaiting) {
		t.Fatal(err)
	}
	var original []byte
	if err := rt.database.QueryRow(`SELECT receipt FROM studio_selections`).Scan(&original); err != nil {
		t.Fatal(err)
	}
	transferTakeoverRun(t, rt, now, q, &c)
	blocked = false
	r, err := executor.ExecuteCodex(context.Background(), c, rt.agents.codex)
	if err != nil || r.Outcome != "completed" || wire.calls.Load() != 1 {
		t.Fatal("reservation recovery", r.Outcome, err)
	}
	assertFixedReservationSelection(t, rt, original)
}

func assertFixedReservationSelection(t *testing.T, rt *bridgeRuntime, original []byte) {
	t.Helper()
	var current []byte
	if err := rt.database.QueryRow(`SELECT receipt FROM studio_selections`).Scan(&current); err != nil {
		t.Fatal(err)
	}
	if string(current) != string(original) {
		t.Fatal("selection changed")
	}
	for _, table := range []string{"flow_call_reservations", "studio_selection_reservations", "studio_http_intents"} {
		var count int
		if err := rt.database.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 1 {
			t.Fatal(table, count, err)
		}
	}
}

func TestContextRefusalTakeoverReplaysOriginalAction(t *testing.T) {
	for _, afterAck := range []bool{false, true} {
		t.Run(map[bool]string{false: "lost-ack", true: "after-ack-before-terminal"}[afterAck], func(t *testing.T) { testContextRefusalTakeover(t, afterAck) })
	}
}

func testContextRefusalTakeover(t *testing.T, afterAck bool) {
	t.Helper()
	rt, binding, now, wire, _ := takeoverRuntime(t)
	binding.Budget.InputTokens = &studio.BudgetLimit{Value: 0, Source: "bounded-probe", Principal: "fixture", Reason: "prove no-send recovery"}
	q, _, c := admitTakeoverRun(t, rt, binding)
	port := agentDispatchPort(rt.root.flow)
	apply, blocked := port.ApplyAction, true
	port.ApplyAction = func(ctx context.Context, action studio.SettlementAction) (studio.SettlementAck, error) {
		ack, err := apply(ctx, action)
		if err == nil && blocked && !afterAck {
			return studio.SettlementAck{}, errors.New("lost committed ack")
		}
		return ack, err
	}
	if afterAck {
		if _, err := rt.database.Exec(`CREATE TRIGGER interrupt_terminal BEFORE UPDATE OF result ON studio_loops BEGIN SELECT RAISE(ABORT,'terminal storage interruption'); END`); err != nil {
			t.Fatal(err)
		}
	}
	httpExecutor := studio.NewCodexExecutor(rt.agents.store, port)
	if _, err := rt.agents.executor.ExecuteCodex(context.Background(), c, httpExecutor); !errors.Is(err, studio.ErrRunWaiting) {
		t.Fatal(err)
	}
	if afterAck {
		if _, err := rt.database.Exec(`DROP TRIGGER interrupt_terminal`); err != nil {
			t.Fatal(err)
		}
	}
	transferTakeoverRun(t, rt, now, q, &c)
	blocked = false
	r, err := rt.agents.executor.ExecuteCodex(context.Background(), c, httpExecutor)
	if err != nil || r.Outcome != "invocation_unavailable" || wire.calls.Load() != 0 {
		t.Fatal("controlled park lost", r.Outcome, err)
	}
	var holds int
	if err := rt.database.QueryRow(`SELECT count(*) FROM flow_call_holds`).Scan(&holds); err != nil || holds != 0 {
		t.Fatal(holds, err)
	}
}
