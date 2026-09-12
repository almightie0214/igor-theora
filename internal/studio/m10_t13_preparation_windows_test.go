package studio

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestM10T13PreparationCallerCancellationStaysFenced(t *testing.T) {
	for _, stage := range []string{"reserve", "no-dispatch-settlement"} {
		t.Run(stage, func(t *testing.T) { testM10T13PreparationCancellation(t, stage) })
	}
}

func testM10T13PreparationCancellation(t *testing.T, stage string) {
	s, c, port := configuredProductionRoute(t, false, func(a *AdmissionCommand, _ *admittedRoute) {
		if stage == "no-dispatch-settlement" {
			a.Origin.NodeRun.Material.TaskObjective = strings.Repeat("large protected objective ", 12000)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reserve, first := port.Reserve, true
	port.Reserve = func(reserveCtx context.Context, binding CallBinding, claim CallExecutionClaim) (ReservationResult, error) {
		r, err := reserve(context.WithoutCancel(reserveCtx), binding, claim)
		if first && stage == "reserve" {
			cancel()
		}
		first = false
		return r, err
	}
	sends, settles := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sends++ }))
	defer server.Close()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Settle: func(settleCtx context.Context, _ ReservationResult, e DispatchEvidence) error {
		if settleCtx.Err() != nil || e.OAuth == nil || !e.OAuth.NoDispatch {
			t.Error("cleanup did not drain original no-send reservation")
		}
		settles++
		if stage == "no-dispatch-settlement" {
			cancel()
		}
		return nil
	}})
	executor.transport.endpoint = server.URL
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "cancel-preparation", WindowSteps: 2}}
	agent := NewAgentExecutor(s, port)
	r, err := agent.ExecuteCodex(ctx, command, executor)
	var terminal []byte
	if scanErr := s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, c.Run).Scan(&terminal); scanErr != nil {
		t.Fatal(scanErr)
	}
	if !errors.Is(err, context.Canceled) || r.Run != c.Run || r.Outcome != "waiting" || len(terminal) != 0 || sends != 0 || settles != 1 {
		t.Fatalf("caller fence lost: outcome=%s run=%s terminal=%d sends=%d settles=%d err=%v", r.Outcome, r.Run, len(terminal), sends, settles, err)
	}
	r, err = agent.ExecuteCodex(context.Background(), command, executor)
	want := map[string]string{"reserve": "preparation_unavailable", "no-dispatch-settlement": string(ContextCapacityExceeded)}[stage]
	if sends != 0 || (err == nil && r.Outcome != want) || (err != nil && !errors.Is(err, ErrRunWaiting)) {
		t.Fatal("cancelled preparation became replayable", err)
	}
}
