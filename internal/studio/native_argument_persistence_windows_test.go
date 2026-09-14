package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestInvocationNativeArgumentsPersistAndReplay(t *testing.T) {
	s, c := nativeHTTPFixture(t)
	ctx := context.Background()
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(m.Admission.Execution.Workspace, "x&y")
	if err = os.WriteFile(path, []byte("original argument target"), 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, strings.ReplaceAll(codecStream(), `\"x\"`, `\"x&y\"`))
	}))
	defer server.Close()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{
		Validate: func(context.Context, ReservationResult) error { return nil },
		Settle:   func(context.Context, ReservationResult, DispatchEvidence) error { return nil },
	})
	executor.transport.endpoint = server.URL
	if _, _, err = s.beginLoop(ctx, LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}); err != nil {
		t.Fatal(err)
	}
	dispatched, err := executor.Dispatch(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := s.ConsumeInvocationTurn(ctx, c.Lane, c.Run, dispatched.Dispatch)
	content, marshalErr := json.Marshal(turn.Content)
	if err != nil || marshalErr != nil || turn.Output != nil || !strings.Contains(string(content), "original argument target") {
		t.Fatalf("persisted arguments: %+v %v", turn, err)
	}
	if err = os.WriteFile(path, []byte("must not be read on replay"), 0600); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := reopened.ConsumeInvocationTurn(ctx, c.Lane, c.Run, dispatched.Dispatch)
	if err != nil || !reflect.DeepEqual(replay, turn) || calls.Load() != 1 {
		t.Fatalf("replay changed receipt or repeated dispatch: %+v %v calls=%d", replay, err, calls.Load())
	}
}
