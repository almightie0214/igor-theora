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

func (w guidanceWire) guidanceAfterLastTool(text string) bool {
	toolResult, guidance := -1, -1
	for i, item := range w.Input {
		if item.Type == "function_call_output" {
			toolResult = i
		}
		if item.Type == "message" && item.Role == "user" && len(item.Content) == 1 && item.Content[0].Type == "input_text" && item.Content[0].Text == text {
			guidance = i
		}
	}
	return guidance > toolResult
}

func (w guidanceWire) progressAfterLastTool() bool {
	lastToolResult := -1
	for i, item := range w.Input {
		if item.Type == "function_call_output" {
			lastToolResult = i
		}
	}
	for _, item := range w.Input[lastToolResult+1:] {
		if item.Type == "message" && len(item.Content) == 1 && strings.HasPrefix(item.Content[0].Text, "Progress ") {
			return true
		}
	}
	return false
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
	httpExecutor := newTestCodexExecutor(s, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { return nil }, Settle: func(context.Context, CallOperation, DispatchEvidence) error { return nil }})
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
	if requests[10].progressAfterLastTool() {
		t.Fatal("guidance repeated after observed progress")
	}
}

func assertGuidanceWire(t *testing.T, wire guidanceWire, guidance string) {
	t.Helper()
	if len(wire.Input) < 2 {
		t.Fatal("missing Tool result and guidance")
	}
	if !wire.guidanceAfterLastTool(guidance) {
		t.Fatalf("guidance was not delivered after the Tool result: %+v", wire.Input)
	}
	if !strings.Contains(guidance, "choose a different source, test, or hypothesis") ||
		!strings.Contains(guidance, "Continue executing the task") || strings.Contains(wire.Instructions, guidance) {
		t.Fatal("missing actionable guidance or wrong instruction authority")
	}
}

func TestAgentProgressGuidancePreservesStopControls(t *testing.T) {
	for _, stop := range []string{"cancel"} {
		t.Run(stop, func(t *testing.T) {
			s, c := nativeHTTPFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			count := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				count++
				fmt.Fprint(w, codecStream())
			}))
			defer server.Close()
			dispatch := invocationBudgetDispatch(s, c, server.URL, func(context.Context, CallOperation, DispatchEvidence) error { return nil })
			controlled := func(ctx context.Context, request InvocationRequest) (string, error) {
				id, err := dispatch(ctx, request)
				if stop == "cancel" && count == 10 {
					cancel()
				}
				return id, err
			}
			command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "guidance-controls", WindowSteps: 2}}
			result, err := NewAgentExecutor(s, ExecutionAuthority{}).ExecutePreparedRun(ctx, command, c.Request, controlled)
			if count != 10 {
				t.Fatalf("stopped at %d instead of explicit control: %v", count, err)
			}
			if stop == "cancel" && (err == nil || result.Outcome != "interrupted") {
				t.Fatalf("caller cancellation ignored: %+v %v", result, err)
			}
		})
	}
}
