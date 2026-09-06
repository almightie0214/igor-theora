package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func nativeFinalStream() string {
	text := `{"contract":"findings_and_verdict","summary":"reviewed","verdict":"pass","findings":[]}`
	content := []any{map[string]any{"type": "output_text", "text": text}}
	item := map[string]any{"id": "m2", "type": "message", "status": "completed", "content": content}
	events := []any{
		map[string]any{"type": "response.created", "response": map[string]any{"id": "r2", "status": "in_progress"}},
		map[string]any{"type": "response.output_item.added", "output_index": 0, "item": map[string]any{"id": "m2", "type": "message"}},
		map[string]any{"type": "response.output_item.done", "output_index": 0, "item": item},
		map[string]any{"type": "response.completed", "response": map[string]any{"id": "r2", "status": "completed", "output": []any{item}, "usage": map[string]any{"input_tokens": 3, "output_tokens": 7}}},
	}
	var out strings.Builder
	for _, event := range events {
		raw, _ := json.Marshal(event)
		fmt.Fprintf(&out, "data: %s\n\n", raw)
	}
	return out.String()
}

func TestNativeLocalHTTPToolResultSubmission(t *testing.T) {
	s, c := nativeHTTPFixture(t)
	ctx := context.Background()
	count := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		if count == 1 {
			fmt.Fprint(w, codecStream())
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		raw, _ := json.Marshal(body)
		if !strings.Contains(string(raw), "function_call_output") || !strings.Contains(string(raw), "native read material") {
			t.Error("missing native result", string(raw))
		}
		fmt.Fprint(w, nativeFinalStream())
	}))
	defer server.Close()
	executor := NewCodexExecutor(s, DispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	first, err := executor.Dispatch(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := s.ConsumeNativeTurn(ctx, c.Lane, c.Run, first.Dispatch)
	if err != nil || turn.Output != nil {
		t.Fatalf("turn: %+v %v", turn, err)
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := reopened.ConsumeNativeTurn(ctx, c.Lane, c.Run, first.Dispatch)
	if err != nil || len(replay.Content) != len(turn.Content) {
		t.Fatal("receipt replay", err)
	}
	c.Request.ID = "native-second"
	c.Request.Content = append(c.Request.Content, turn.Content...)
	c.Mappings = first.OAuth.Mappings
	port := ReservationPort{Availability: func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		return SelectionCapacity{Available: true, Capacity: 2}, nil
	}, Reserve: func(_ context.Context, b CallBinding) (ReservationResult, error) {
		return ReservationResult{ReservationID: "native-second-reservation", Binding: b}, nil
	}}
	selection, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: c.Request.ID, Dispatch: "native-second-dispatch"}, port)
	if err != nil {
		t.Fatal(err)
	}
	c.Selection = selection.ID
	second, err := executor.Dispatch(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	final, err := s.ConsumeNativeTurn(ctx, c.Lane, c.Run, second.Dispatch)
	if err != nil || final.Output == nil || final.Output.Verdict != "pass" || count != 2 {
		t.Fatalf("final %+v %v count=%d", final, err, count)
	}
}

func TestNativeAuthorityRejectsHiddenAndChangedSchema(t *testing.T) {
	s, c := nativeHTTPFixture(t)
	ctx := context.Background()
	for _, tools := range [][]InvocationToolDefinition{
		nativeToolDefinitions([]string{"workspace.write"}),
		{{Name: "workspace.read", Schema: json.RawMessage(`{"type":"object"}`)}},
	} {
		request := c.Request
		request.Tools = tools
		if err := s.authorizeNativeRequest(ctx, c.Lane, c.Run, request); err == nil {
			t.Fatal("authority/schema bypass")
		}
	}
	if _, err := s.NativeTools(ctx, LaneRef{}, c.Run); err == nil {
		t.Fatal("foreign lane")
	}
}

func nativeHTTPFixture(t *testing.T) (*Store, CodexDispatchCommand) {
	_, s, c := oauthDispatchFixture(t)
	ctx := context.Background()
	manifest, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	a := manifest.Admission
	a.Execution.Workspace = t.TempDir()
	a.Origin.NodeRun.RunID = "native-loop-node"
	var material map[string]any
	if err = json.Unmarshal(a.Crew, &material); err != nil {
		t.Fatal(err)
	}
	material["Tools"] = []string{"workspace.read"}
	crewRaw, _ := json.Marshal(material)
	crew, err := CaptureCrewMaterial(crewRaw, sha256.Sum256(crewRaw))
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := s.Admit(ctx, AdmissionCommand{Lane: c.Lane, Origin: a.Origin, Crew: crew, Execution: a.Execution, ContextView: a.ContextView, Budget: a.Budget})
	if err != nil {
		t.Fatal(err)
	}
	c.Run = admitted.ID
	c.Request.ID = "native-first-inv"
	reserve := ReservationPort{Availability: func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		return SelectionCapacity{Available: true, Capacity: 2}, nil
	}, Reserve: func(_ context.Context, b CallBinding) (ReservationResult, error) {
		return ReservationResult{ReservationID: "reserve-" + b.Dispatch, Binding: b}, nil
	}}
	selected, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: c.Request.ID, Dispatch: "native-first"}, reserve)
	if err != nil {
		t.Fatal(err)
	}
	c.Selection = selected.ID
	if err = os.WriteFile(filepath.Join(a.Execution.Workspace, "x"), []byte("native read material"), 0600); err != nil {
		t.Fatal(err)
	}
	c.Request.Tools, err = s.NativeTools(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	c.Request.OutputContract = "findings_and_verdict"
	return s, c
}
