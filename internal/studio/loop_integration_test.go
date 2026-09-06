package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func loopFixture(t *testing.T) (*Store, LoopCommand, ReservationPort) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "loop.sqlite"))
	c, port := selectionFixture(t, s, true)
	m, err := s.Manifest(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	var material map[string]any
	if err = json.Unmarshal(m.Admission.Crew, &material); err != nil {
		t.Fatal(err)
	}
	material["Tools"] = []string{"workspace.write", "workspace.read"}
	raw, _ := json.Marshal(material)
	crew, err := CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	a := m.Admission
	a.Origin.NodeRun.RunID = "loop-node"
	a.Execution.Workspace = t.TempDir()
	admitted, err := s.Admit(context.Background(), AdmissionCommand{Lane: c.Lane, Origin: a.Origin, Crew: crew, Execution: a.Execution, ContextView: a.ContextView, Budget: a.Budget})
	if err != nil {
		t.Fatal(err)
	}
	secret, err := protectCredential([]byte("fixture-secret"))
	if err != nil {
		t.Skip("native secret backend unavailable")
	}
	if _, err = s.db.Exec(`INSERT INTO studio_credentials VALUES('opaque','account-a',?)`, secret); err != nil {
		t.Fatal(err)
	}
	// Stateless fixture port is safe for parallel Run reservations.
	port.Reserve = func(_ context.Context, b CallBinding) (ReservationResult, error) {
		return ReservationResult{ReservationID: "reservation-" + b.CommandID, Binding: b}, nil
	}
	return s, LoopCommand{Lane: c.Lane, Run: admitted.ID, MaxOutputTokens: 1024, Progress: ProgressPolicy{Revision: "fixture-v1", WindowSteps: 4}}, port
}

func loopHTTP(s *Store, url string) *HTTPExecutor {
	e := NewHTTPExecutor(s, DispatchPort{
		Validate: func(context.Context, ReservationResult) error { return nil },
		Settle:   func(context.Context, ReservationResult, DispatchEvidence) error { return nil },
	})
	e.endpoint = url
	return e
}

func replyLoop(w http.ResponseWriter, text string) {
	_ = json.NewEncoder(w).Encode(map[string]any{"id": "chat-fixture", "object": "chat.completion", "model": "gpt-4.1-2025-04-14", "choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": text}}}, "usage": map[string]int{"prompt_tokens": 10, "completion_tokens": 10, "total_tokens": 20}})
}

const reviewTerminal = `{"kind":"terminal","output":{"contract":"findings_and_verdict","summary":"reviewed","verdict":"pass","findings":[]}}`

func TestAgentLoopModelToolModelReplay(t *testing.T) {
	s, c, port := loopFixture(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		n := calls.Add(1)
		if n == 1 {
			replyLoop(w, `{"kind":"tool","tool":{"name":"workspace.write","path":"result.txt","content":"hello"}}`)
			return
		}
		var body struct {
			Messages []ChatMessage `json:"messages"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		count := 0
		for _, message := range body.Messages {
			if strings.Contains(message.Content, `"Receipt"`) {
				count++
			}
		}
		if count != 1 {
			t.Errorf("ToolResult applied %d times", count)
		}
		replyLoop(w, reviewTerminal)
	}))
	defer server.Close()
	executor := NewAgentExecutor(s, loopHTTP(s, server.URL), port)
	result, err := executor.Execute(context.Background(), c)
	if err != nil || result.Outcome != "completed" || len(result.Calls) != 1 || len(result.Dispatches) != 2 || result.OutputDigest == ([32]byte{}) {
		t.Fatalf("%+v %v", result, err)
	}
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := NewAgentExecutor(reopened, loopHTTP(reopened, server.URL), port).Execute(context.Background(), c)
	if err != nil || !reflect.DeepEqual(replay, result) || calls.Load() != 2 {
		t.Fatalf("replay %+v %v", replay, err)
	}
	if err = validateLoopOutput(replay.Output, "findings_and_verdict"); err != nil {
		t.Fatal("replayed output violates contract", err)
	}
	c.Lane.Agent = "foreign"
	if _, err = executor.Execute(context.Background(), c); err == nil {
		t.Fatal("foreign Run accepted")
	}
}
