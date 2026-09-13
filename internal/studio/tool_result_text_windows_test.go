package studio

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestByteRangeUTF8ReceiptSurvivesLoopResume(t *testing.T) {
	s, c, reserve := configuredProductionRoute(t, false, func(*AdmissionCommand, *admittedRoute) {})
	ctx := context.Background()
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(m.Admission.Execution.Workspace, "x"), []byte("한글"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`CREATE TRIGGER retain_byte_receipt BEFORE INSERT ON studio_selections WHEN NEW.invocation LIKE '%-inv-2' BEGIN SELECT RAISE(ABORT,'pause after byte-range Tool receipt'); END`); err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			fmt.Fprint(w, strings.ReplaceAll(codecStream(), `\"x\"}`, `\"x\",\"offset\":0,\"limit\":1}`))
			return
		}
		assertEncodedToolWire(t, r)
		fmt.Fprint(w, nativeFinalStream())
	}))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	httpExecutor.transport.endpoint = server.URL
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 2}}
	if _, err = NewAgentExecutor(s, reserve).ExecuteCodex(ctx, command, httpExecutor); !errors.Is(err, ErrRunWaiting) || calls != 1 {
		t.Fatal("retained receipt boundary missing", calls, err)
	}
	before := retainedByteReceipt(t, s, c.Run)
	if _, err = s.db.Exec(`DROP TRIGGER retain_byte_receipt`); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	httpExecutor.store = reopened
	result, err := NewAgentExecutor(reopened, reserve).ExecuteCodex(ctx, command, httpExecutor)
	if err != nil || result.Outcome != "completed" || result.Run != c.Run || calls != 2 {
		t.Fatal("byte-result resume failed", result.Outcome, calls, err)
	}
	if !bytes.Equal(before, retainedByteReceipt(t, reopened, c.Run)) {
		t.Fatal("replay modified the original Tool receipt")
	}
}

func retainedByteReceipt(t *testing.T, s *Store, run AgentRunID) []byte {
	t.Helper()
	var raw []byte
	if err := s.db.QueryRow(`SELECT receipt FROM studio_tool_calls WHERE run_id=?`, run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var receipt ToolResult
	if err := json.Unmarshal(raw, &receipt); err != nil || !bytes.Equal(receipt.Output, []byte{0xed}) || receipt.Size != 1 {
		t.Fatal("byte range was altered", receipt.Output, receipt.Size, err)
	}
	return raw
}

func assertEncodedToolWire(t *testing.T, r *http.Request) {
	t.Helper()
	var wire struct {
		Input []struct{ Type, Output string }
	}
	if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
		t.Error(err)
		return
	}
	for _, item := range wire.Input {
		if item.Type != "function_call_output" {
			continue
		}
		var result InvocationToolResult
		if err := json.Unmarshal([]byte(item.Output), &result); err != nil {
			t.Error(err)
			return
		}
		raw, err := base64.StdEncoding.DecodeString(result.Output)
		if err != nil || result.OutputEncoding != "base64" || !bytes.Equal(raw, []byte{0xed}) || result.Size != 1 {
			t.Error("explicit lossless encoding missing", result.OutputEncoding, raw, err)
		}
		return
	}
	t.Error("Tool result missing from worker request")
}
