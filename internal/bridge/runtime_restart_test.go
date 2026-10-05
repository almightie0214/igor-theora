package bridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/bridgewire"
	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestRestartWaitsForOwnerActivityAndFencesAdmission(t *testing.T) {
	for _, kind := range []string{"scan", "model", "dispatch"} {
		t.Run(kind, func(t *testing.T) {
			rt := &agentRuntime{cancels: make(map[uint64]context.CancelFunc), dispatches: make(map[flow.ExecutionDispatch]context.CancelFunc)}
			var release func()
			switch kind {
			case "scan":
				release, _ = rt.beginActivity()
			case "model":
				_, release, _ = rt.begin(t.Context())
			case "dispatch":
				_, release, _ = rt.trackDispatch(t.Context(), flow.ExecutionRequest{Project: "project", RunID: "run"})
			}
			if rt.prepareRestart() {
				t.Fatal("active owner work was fenced")
			}
			another, ok := rt.beginActivity()
			if !ok {
				t.Fatal("busy probe stopped admission")
			}
			another()
			release()
			if !rt.prepareRestart() {
				t.Fatal("idle owner not fenced")
			}
			if _, ok := rt.beginActivity(); ok {
				t.Fatal("new activity after fence")
			}
			if _, _, err := rt.begin(t.Context()); err == nil {
				t.Fatal("new model after fence")
			}
			ctx, done, err := rt.trackDispatch(t.Context(), flow.ExecutionRequest{Project: "project", RunID: "late"})
			if err != nil {
				t.Fatal(err)
			}
			defer done()
			if ctx.Err() == nil {
				t.Fatal("late dispatch not canceled")
			}
		})
	}
}

func TestRestartControlBusyThenIdleKeepsShutdown(t *testing.T) {
	output := newLockedBuffer()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serializer := startEventSerializer(cancel, strings.Repeat("a", 32), output)
	defer serializer.close()
	events := newLifecycleEvents(serializer)
	if _, err := events.emitReady(ctx); err != nil {
		t.Fatal(err)
	}
	idle := false
	events.prepareRestart = func() bool { return idle }
	if err := events.requestRestart(); err != nil {
		t.Fatal(err)
	}
	idle = true
	if err := events.requestRestart(); err != nil {
		t.Fatal(err)
	}
	decoder := bridgewire.NewEventDecoder(output)
	if got := decodeEvent(t, decoder, time.Second); got.Type != bridgewire.EventReady {
		t.Fatal(got)
	}
	if got := decodeEvent(t, decoder, time.Second); got.Type != bridgewire.EventRestartReady {
		t.Fatal(got)
	}
	var commands strings.Builder
	if err := bridgewire.EncodeCommand(&commands, bridgewire.Command{Type: bridgewire.CommandPrepareRestart, SpawnID: strings.Repeat("a", 32), Reason: bridgewire.ReasonMaestroStop}); err != nil {
		t.Fatal(err)
	}
	if err := bridgewire.EncodeCommand(&commands, bridgewire.Command{Type: bridgewire.CommandShutdown, SpawnID: strings.Repeat("a", 32), Reason: bridgewire.ReasonMaestroStop}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	result := readControl(strings.NewReader(commands.String()), strings.Repeat("a", 32), func() error { calls++; return nil })
	if result.err != nil || result.reason != bridgewire.ReasonMaestroStop || calls != 1 {
		t.Fatal(result, calls)
	}
}

func TestRestartFenceRejectsNewHTTPWork(t *testing.T) {
	rt := &bridgeRuntime{agents: &agentRuntime{cancels: make(map[uint64]context.CancelFunc), dispatches: make(map[flow.ExecutionDispatch]context.CancelFunc)}}
	if !rt.prepareRestart() {
		t.Fatal("not idle")
	}
	server := &LocalAPIServer{runtime: rt}
	response := httptest.NewRecorder()
	server.serveHTTP(response, httptest.NewRequest(http.MethodPost, "http://localhost/api/task/start", strings.NewReader("{}")))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatal(response.Code)
	}

}
