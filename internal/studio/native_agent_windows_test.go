package studio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestNativeAgentProgressAndRestart(t *testing.T) {
	for _, progressing := range []bool{true, false} {
		t.Run(fmt.Sprint(progressing), func(t *testing.T) {
			s, c := nativeHTTPFixture(t)
			ctx := context.Background()
			manifest, err := s.Manifest(ctx, c.Lane, c.Run)
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				count++
				if progressing && count == 62 {
					fmt.Fprint(w, nativeFinalStream())
					return
				}
				material := "unchanged"
				if progressing {
					material = fmt.Sprintf("new fact %d", count)
				}
				if err := os.WriteFile(filepath.Join(manifest.Admission.Execution.Workspace, "x"), []byte(material), 0600); err != nil {
					t.Error(err)
				}
				fmt.Fprint(w, codecStream())
			}))
			defer server.Close()
			executor := NewCodexExecutor(s, DispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
			executor.transport.endpoint = server.URL
			var mappings []NativeCallMapping
			reserve := ReservationPort{Availability: func(context.Context, SelectionRoute) (SelectionCapacity, error) {
				return SelectionCapacity{true, 0, 2}, nil
			}, Reserve: func(_ context.Context, b CallBinding) (ReservationResult, error) {
				return ReservationResult{ReservationID: "reserve-" + b.Dispatch, Binding: b}, nil
			}}
			dispatch := func(ctx context.Context, input InvocationRequest) (string, error) {
				selection, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: input.ID, Dispatch: input.ID + "-http"}, reserve)
				if err != nil {
					return "", err
				}
				command := c
				command.Selection = selection.ID
				command.Request = input
				command.Mappings = mappings
				out, err := executor.Dispatch(ctx, command)
				if err != nil {
					return out.Dispatch, fmt.Errorf("dispatch at response %d, context %s: %w", count, command.ContextView, err)
				}
				if out.OAuth != nil {
					mappings = append(mappings, out.OAuth.Mappings...)
				}
				return out.Dispatch, err
			}
			command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "native-progress", WindowSteps: 2}}
			agent := NewAgentExecutor(s, ReservationPort{})
			result, err := agent.ExecuteNative(ctx, command, c.Request, dispatch)
			if err != nil {
				t.Fatalf("responses=%d dispatches=%d tools=%d outcome=%s: %v", count, len(result.Dispatches), len(result.Calls), result.Outcome, err)
			}
			if progressing {
				if result.Outcome != "completed" || count != 62 {
					t.Fatalf("%+v count=%d", result, count)
				}
			} else if result.Outcome != "no_progress" || count != 8 {
				t.Fatalf("%+v count=%d", result, count)
			}
			before := count
			replay, err := agent.ExecuteNative(ctx, command, c.Request, dispatch)
			if err != nil || !reflect.DeepEqual(result, replay) || count != before {
				t.Fatal("restart dispatched", err)
			}
			changed := c.Request
			changed.Instructions = append(changed.Instructions, strings.Repeat("changed", 2))
			if _, err = agent.ExecuteNative(ctx, command, changed, dispatch); err == nil {
				t.Fatal("changed request replay")
			}
		})
	}
}
