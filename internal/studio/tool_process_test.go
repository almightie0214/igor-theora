package studio

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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
	m, err := admitSessionFixture(s, t.Context(), c)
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
	origin, err := admitSessionFixture(s, t.Context(), c)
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

func TestCrossRunToolSourceRequiresBoundWorkContinuation(t *testing.T) {
	f := newCrossRunToolSourceFixture(t)
	request := cloneInvocationRequest(*f.head.Invocation)
	request.ID = "successor-turn"
	request.Content = append(request.Content, InvocationContent{ID: "successor-prompt", Kind: "text", Role: "user", Text: "continue"})
	projected, _, err := f.store.projectActiveContext(t.Context(), f.current.Admission.Lane, f.current.ID, request)
	if err != nil {
		t.Fatal("authorized predecessor projection was rejected", err)
	}
	f.replaceHead(t, projected)

	call := ToolCall{Lane: f.current.Admission.Lane, Run: f.current.ID, OriginRun: f.origin.ID, Invocation: projected.ID, ID: "reopen-prior", Tool: "source.read", Source: f.call, Offset: 2200, Limit: 19}
	got, err := f.store.DispatchTool(t.Context(), call)
	if err != nil || got.Status != ToolSucceeded || !bytes.Equal(got.Output, f.body[call.Offset:call.Offset+call.Limit]) {
		t.Fatal("authorized continuation could not reopen exact predecessor bytes", got, err)
	}

	source := ActiveWorkSource{OriginRun: f.origin.ID, Invocation: f.invocation, Call: f.call, Receipt: f.receipt, OutputDigest: fmt.Sprintf("%x", sha256.Sum256(f.body)), OriginalSize: uint64(len(f.body))}
	delta := emptyActiveWorkUpdate(initialActiveWorkRevision)
	delta.RequiredSources = []ActiveWorkSourceChange{{Operation: "add", ID: "prior-source", Value: &source}}
	update := activeWorkCall(t, f.current.ID, projected.ID, "retain-prior-source", delta)
	if _, err = f.store.applyActiveWorkUpdate(t.Context(), f.current.Admission.Lane, update); err != nil {
		t.Fatal("authorized predecessor source was not retained by ActiveWork", err)
	}
}

func TestCrossRunToolSourceRejectsUnboundChangedAuthorityAndReviewer(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*crossRunToolSourceFixture)
	}{
		{name: "unbound", mutate: func(f *crossRunToolSourceFixture) { f.call = "not-bound" }},
		{name: "changed authority", mutate: func(f *crossRunToolSourceFixture) {
			var crew map[string]any
			if json.Unmarshal(f.current.Admission.Crew, &crew) != nil {
				t.Fatal("invalid fixture Crew")
			}
			crew["Tools"] = []string{"workspace.read"}
			f.current.Admission.Crew, _ = json.Marshal(crew)
			f.current.Admission.CrewDigest = sha256.Sum256(f.current.Admission.Crew)
		}},
		{name: "reviewer", mutate: func(f *crossRunToolSourceFixture) { f.current.Admission.Review = &ReviewerPacket{} }},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newCrossRunToolSourceFixture(t)
			test.mutate(&f)
			if _, err := f.store.reopenToolSource(t.Context(), f.current, f.origin.ID, f.call, 0, 1); err == nil {
				t.Fatal("unauthorized predecessor source was reopened")
			}
		})
	}
}

type crossRunToolSourceFixture struct {
	store            *Store
	origin, current  RunManifest
	head             ContextView
	body             []byte
	invocation, call string
	receipt          string
}

func newCrossRunToolSourceFixture(t *testing.T) crossRunToolSourceFixture {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "cross-run-bound-source.sqlite"))
	command := manifestFixture(t, s)
	var crew map[string]any
	if err := json.Unmarshal([]byte(command.Crew.content), &crew); err != nil {
		t.Fatal(err)
	}
	crew["Tools"] = []string{"source.read"}
	rawCrew, _ := json.Marshal(crew)
	command.Crew, _ = CaptureCrewMaterial(rawCrew, sha256.Sum256(rawCrew))
	origin, err := admitSessionFixture(s, t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}

	body := bytes.Repeat([]byte("prior-evidence-"), 300)
	receipt := ToolResult{Run: origin.ID, Invocation: "origin-invocation", Call: "origin-call", Status: ToolSucceeded, Output: body, Digest: sha256.Sum256(body), Size: len(body)}
	rawReceipt, _ := json.Marshal(receipt)
	requestDigest := sha256.Sum256([]byte("origin request"))
	if _, err = s.db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt,source) VALUES(?,?,?,?,?)`, origin.ID, receipt.Call, requestDigest[:], rawReceipt, body); err != nil {
		t.Fatal(err)
	}
	request := invocationFixture()
	result := InvocationToolResult{Call: receipt.Call, Invocation: receipt.Invocation, Status: receipt.Status, Output: string(body), Source: receipt.Call, EffectReceipt: "tool/origin-call/receipt", Size: uint64(len(body))}
	request.Content = append(request.Content,
		InvocationContent{ID: receipt.Call, Kind: "tool_call", Role: "assistant", Call: &InvocationToolCall{ID: receipt.Call, Invocation: receipt.Invocation, Name: "workspace.read", Arguments: json.RawMessage(`{"path":"large"}`)}},
		InvocationContent{ID: receipt.Call + "-result", Kind: "tool_result", Role: "tool", Result: &result},
	)
	projected, _, err := s.projectActiveContext(t.Context(), command.Lane, origin.ID, request)
	if err != nil {
		t.Fatal(err)
	}
	originHead := ContextView{Run: origin.ID, ManifestDigest: origin.Digest, State: "ready", Checkpoint: "origin checkpoint", RemainingWork: "continue", Invocation: &projected}
	if err = installActiveWorkTestView(t, s, &originHead); err != nil {
		t.Fatal(err)
	}
	loop, _, err := s.beginLoop(t.Context(), LoopCommand{Run: origin.ID, Lane: command.Lane})
	if err != nil {
		t.Fatal(err)
	}
	loop.Run, loop.ManifestDigest, loop.Outcome, loop.ContextView = origin.ID, origin.Digest, "account_unavailable", originHead.ID
	if err = s.saveLoop(t.Context(), &loop); err != nil {
		t.Fatal(err)
	}

	next := *command.Origin.WorkExecution
	next.RunID, next.ContinuationRun = "successor-node-run", next.RunID
	next.ContextSourceRun = next.ContinuationRun
	next.WorkspaceSourceRun, next.AccountingSourceRun = next.ContextSourceRun, next.ContextSourceRun
	command.Origin.WorkExecution = &next
	current, err := s.AdmitWorkContinuation(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	currentRequest := cloneInvocationRequest(projected)
	currentRequest.ID = "successor-initial"
	currentHead := ContextView{Run: current.ID, ManifestDigest: current.Digest, State: "ready", Checkpoint: "successor checkpoint", RemainingWork: "continue", Invocation: &currentRequest}
	if err = installActiveWorkTestView(t, s, &currentHead); err != nil {
		t.Fatal(err)
	}
	return crossRunToolSourceFixture{s, origin, current, currentHead, body, receipt.Invocation, receipt.Call, result.EffectReceipt}
}

func (f *crossRunToolSourceFixture) replaceHead(t *testing.T, request InvocationRequest) {
	t.Helper()
	err := f.store.transaction(t.Context(), func(tx *sql.Tx) error {
		next := f.head
		next.ID, next.Previous, next.Invocation = "", f.head.ID, &request
		if err := saveContextView(t.Context(), tx, &next); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE studio_context_heads SET view_id=? WHERE run_id=? AND view_id=?`, next.ID, f.current.ID, f.head.ID); err != nil {
			return err
		}
		f.head = next
		return nil
	})
	if err != nil {
		t.Fatal(err)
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
