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
	"testing"
)

type guidanceWire struct {
	Instructions string
	Tools        []json.RawMessage
	Input        []struct {
		Type, Role string
		Content    []struct{ Type, Text string }
	}
}

func TestCodexProgressGuidanceReachesWireAndRecovers(t *testing.T) {
	s, c, reserve := productionRouteSetup(t, false)
	ctx := context.Background()
	manifest, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	var requests []guidanceWire
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wire guidanceWire
		if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
			t.Error(err)
		}
		requests = append(requests, wire)
		if len(requests) == 11 {
			fmt.Fprint(w, nativeFinalStream())
			return
		}
		material := "unchanged"
		if len(requests) >= 9 {
			material = "new evidence after guidance"
		}
		if err := os.WriteFile(filepath.Join(manifest.Admission.Execution.Workspace, "x"), []byte(material), 0600); err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, codecStream())
	}))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	httpExecutor.transport.endpoint = server.URL
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "wire-guidance", WindowSteps: 2}}
	result, err := NewAgentExecutor(s, reserve).ExecuteCodex(ctx, command, httpExecutor)
	if err != nil || result.Outcome != "completed" || len(requests) != 11 {
		t.Fatalf("outcome=%s requests=%d err=%v", result.Outcome, len(requests), err)
	}
	assertDurableProgressGuidance(t, s, command, requests)
}

func assertDurableProgressGuidance(t *testing.T, s *Store, c LoopCommand, requests []guidanceWire) {
	t.Helper()
	ctx := context.Background()
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []uint64{4, 6, 8} {
		checkpoint, err := reopened.ProgressCheckpoint(ctx, c.Lane, c.Run, step)
		if err != nil || checkpoint.Action != "correct" || checkpoint.Guidance == "" || checkpoint.Generation != 2 {
			t.Fatalf("checkpoint=%+v err=%v", checkpoint, err)
		}
		assertGuidanceWire(t, requests[step], checkpoint.Guidance)
	}
	for i, request := range requests {
		if request.Instructions != requests[0].Instructions || !reflect.DeepEqual(request.Tools, requests[0].Tools) {
			t.Fatalf("guidance changed instructions or Tools at request %d", i+1)
		}
	}
	recovered, err := reopened.ProgressCheckpoint(ctx, c.Lane, c.Run, 10)
	if err != nil || recovered.Action != "renew" || recovered.NoProgressWindows != 0 || recovered.Guidance != "" {
		t.Fatalf("recovered=%+v err=%v", recovered, err)
	}
	if last := requests[10].Input; last[len(last)-1].Type != "function_call_output" {
		t.Fatal("guidance repeated after observed progress")
	}
}

func assertGuidanceWire(t *testing.T, wire guidanceWire, guidance string) {
	t.Helper()
	if len(wire.Input) < 2 {
		t.Fatal("missing Tool result and guidance")
	}
	last := wire.Input[len(wire.Input)-1]
	if last.Type != "message" || last.Role != "user" || len(last.Content) != 1 ||
		last.Content[0].Type != "input_text" || last.Content[0].Text != guidance ||
		wire.Input[len(wire.Input)-2].Type != "function_call_output" {
		t.Fatalf("guidance was not delivered after the Tool result: %+v", wire.Input)
	}
	if !strings.Contains(guidance, "choose a different source, test, or hypothesis") ||
		!strings.Contains(guidance, "Continue executing the task") || strings.Contains(wire.Instructions, guidance) {
		t.Fatal("missing actionable guidance or wrong instruction authority")
	}
}

func TestNativeProgressGuidancePreservesStopControls(t *testing.T) {
	for _, stop := range []string{"budget", "cancel"} {
		t.Run(stop, func(t *testing.T) {
			s, c := nativeHTTPFixture(t)
			if stop == "budget" {
				c = nativeBudgetRun(t, s, c, 10, "")
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			count := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				count++
				fmt.Fprint(w, codecStream())
			}))
			defer server.Close()
			dispatch := nativeBudgetDispatch(s, c, server.URL, func(context.Context, ReservationResult, DispatchEvidence) error { return nil })
			controlled := func(ctx context.Context, request InvocationRequest) (string, error) {
				id, err := dispatch(ctx, request)
				if stop == "cancel" && count == 10 {
					cancel()
				}
				return id, err
			}
			command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "guidance-controls", WindowSteps: 2}}
			result, err := NewAgentExecutor(s, ReservationPort{}).ExecuteNative(ctx, command, c.Request, controlled)
			if count != 10 {
				t.Fatalf("stopped at %d instead of explicit control: %v", count, err)
			}
			if stop == "budget" && (err != nil || result.Outcome != "budget_exhausted" || result.Budget.Reason != "step_limit") {
				t.Fatalf("explicit budget lost: %+v %v", result, err)
			}
			if stop == "cancel" && (err == nil || result.Outcome != "interrupted") {
				t.Fatalf("caller cancellation ignored: %+v %v", result, err)
			}
		})
	}
}
