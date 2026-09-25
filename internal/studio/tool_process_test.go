package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func TestToolSourceReopensFileAndProcessEvidence(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "tool-source.sqlite"))
	c := manifestFixture(t, s)
	var crew map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &crew); err != nil {
		t.Fatal(err)
	}
	crew["Tools"] = []string{"source.read"}
	rawCrew, _ := json.Marshal(crew)
	c.Crew, _ = CaptureCrewMaterial(rawCrew, sha256.Sum256(rawCrew))
	m, err := s.Admit(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}

	fileBody := []byte("stored-file-evidence")
	fileReceipt := ToolResult{Run: m.ID, Invocation: "file-inv", Call: "file-call", Status: ToolSucceeded, Output: fileBody, Digest: sha256.Sum256(fileBody), Size: len(fileBody)}
	fileRaw, _ := json.Marshal(fileReceipt)
	requestDigest := sha256.Sum256([]byte("file request"))
	if _, err = s.db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt,source) VALUES(?,?,?,?,?)`, m.ID, fileReceipt.Call, requestDigest[:], fileRaw, fileBody); err != nil {
		t.Fatal(err)
	}

	processes := []processReceipt{
		{Run: m.ID, Invocation: "success-inv", Call: "success-call", Status: ToolSucceeded, ExitCode: 0, Stdout: []byte("successful command output")},
		{Run: m.ID, Invocation: "failure-inv", Call: "failure-call", Status: ToolFailed, ExitCode: 1, Stderr: []byte("failed command output")},
		{Run: m.ID, Invocation: "test-inv", Call: "test-call", Status: ToolFailed, ExitCode: 1, Stdout: []byte("--- FAIL: TestFocused")},
	}
	for _, process := range processes {
		raw, _ := json.Marshal(process)
		if _, err = s.db.Exec(`INSERT INTO studio_process_calls(run_id,call_id,receipt) VALUES(?,?,?)`, m.ID, process.Call, raw); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		call string
		body []byte
	}{
		{fileReceipt.Call, fileBody},
	}
	for _, process := range processes {
		result := processToolResult(process)
		tests = append(tests, struct {
			call string
			body []byte
		}{process.Call, result.Output})
	}
	for i, test := range tests {
		t.Run(test.call, func(t *testing.T) {
			before := storedToolEvidence(t, s, m.ID, test.call)
			offset, limit := len(test.body)/3, 7
			call := ToolCall{Lane: c.Lane, Run: m.ID, Invocation: "reopen-inv", ID: "reopen-" + test.call, Tool: "source.read", Source: test.call, Offset: offset, Limit: limit}
			got, err := s.DispatchTool(t.Context(), call)
			if err != nil || got.Status != ToolSucceeded || !bytes.Equal(got.Output, test.body[offset:offset+min(limit, len(test.body)-offset)]) {
				t.Fatal("bounded reopen", got, err)
			}
			if after := storedToolEvidence(t, s, m.ID, test.call); !bytes.Equal(before, after) {
				t.Fatal("source receipt changed during reopen")
			}
			if i == 0 {
				call.ID, call.Offset = "outside-range", len(test.body)+1
				outside, err := s.DispatchTool(t.Context(), call)
				if err == nil && outside.Status == ToolSucceeded {
					t.Fatal("out-of-range source read accepted")
				}
			}
		})
	}

	message, err := s.ToolContextMessage(t.Context(), c.Lane, m.ID, processes[1].Call, 32)
	if err != nil {
		t.Fatal(err)
	}
	var projection struct {
		Receipt   ToolResult
		ExactOpen string
	}
	if json.Unmarshal([]byte(message.Content), &projection) != nil || projection.Receipt.Call != processes[1].Call || projection.ExactOpen == "" {
		t.Fatal("process receipt did not retain exact-open identity", message.Content)
	}
}

func TestCrossRunToolSourceFailsClosedWithoutContextBinding(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "cross-run-source.sqlite"))
	c := manifestFixture(t, s)
	origin, err := s.Admit(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	current := origin
	current.ID = "current-run"
	current.Admission.Budget.PreviousRun = origin.ID
	if _, err = s.reopenToolSource(t.Context(), current, origin.ID, "origin-call", 0, 1); !errors.Is(err, ErrConflict) {
		t.Fatal("PreviousRun widened source authority", err)
	}
}

func storedToolEvidence(t *testing.T, s *Store, run AgentRunID, call string) []byte {
	t.Helper()
	var raw []byte
	err := s.db.QueryRow(`SELECT receipt FROM studio_tool_calls WHERE run_id=? AND call_id=? UNION ALL SELECT receipt FROM studio_process_calls WHERE run_id=? AND call_id=?`, run, call, run, call).Scan(&raw)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
