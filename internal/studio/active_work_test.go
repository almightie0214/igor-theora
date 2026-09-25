package studio

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestActiveWorkProjection(t *testing.T) {
	s, command, _ := productionRouteFixture(t)
	call, turn, viewRows := assertActiveWorkControl(t, s, command)
	assertActiveWorkReplay(t, s, command, call, turn, viewRows)
	assertActiveWorkReplacement(t, s, command)
}

func assertActiveWorkControl(t *testing.T, s *Store, command CodexDispatchCommand) (ToolCall, InvocationTurn, int) {
	t.Helper()
	tools, err := s.InvocationTools(t.Context(), command.Lane, command.Run)
	if err != nil || !slices.ContainsFunc(tools, func(tool InvocationToolDefinition) bool { return tool.Name == "context.update" }) {
		t.Fatal("stable context.update control missing", err)
	}
	call := activeWorkCall(t, command.Run, command.Request.ID, "update-active-work", ActiveWorkUpdate{
		Decisions:     []string{"keep source validation at the Studio boundary"},
		OpenQuestions: []string{"which bounded excerpt is needed next?"},
		NextJudgment:  "inspect the referenced receipt",
	})
	turn, err := s.consumeNativeCalls(t.Context(), command.Lane, command.Run, "response-1", []plannedNativeCall{{Call: call, Wire: InvocationToolCall{ID: call.ID, Invocation: call.Invocation, Name: call.Tool}}}, nil, InvocationTurn{})
	if err != nil || len(turn.Content) != 1 || len(turn.calls) != 0 {
		t.Fatal("context update was not consumed as a runtime control", err, len(turn.Content), len(turn.calls))
	}
	head, err := s.ContextHead(t.Context(), command.Lane, command.Run)
	if err != nil || head.ActiveWork == nil || head.ActiveWork.State.NextJudgment != "inspect the referenced receipt" {
		t.Fatal("active work was not persisted on the current Context View", err, head.ActiveWork)
	}
	var viewRows int
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM studio_context_views WHERE run_id=?`, command.Run).Scan(&viewRows); err != nil {
		t.Fatal(err)
	}
	return call, turn, viewRows
}

func assertActiveWorkReplay(t *testing.T, s *Store, command CodexDispatchCommand, call ToolCall, turn InvocationTurn, viewRows int) {
	t.Helper()
	replayed, err := s.consumeNativeCalls(t.Context(), command.Lane, command.Run, "response-1", []plannedNativeCall{{Call: call}}, nil, InvocationTurn{})
	if err != nil || len(replayed.Content) != 1 || replayed.Content[0].Result.EffectReceipt != turn.Content[0].Result.EffectReceipt {
		t.Fatal("exact context update replay changed its result", err)
	}
	var replayViews, toolRows int
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM studio_context_views WHERE run_id=?`, command.Run).Scan(&replayViews); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM studio_tool_calls WHERE run_id=? AND call_id=?`, command.Run, call.ID).Scan(&toolRows); err != nil || replayViews != viewRows || toolRows != 0 {
		t.Fatal("context update replay duplicated durable state or created a Tool receipt", err, viewRows, replayViews, toolRows)
	}
}

func assertActiveWorkReplacement(t *testing.T, s *Store, command CodexDispatchCommand) {
	t.Helper()
	request := command.Request
	request.Content = append(request.Content, InvocationContent{ID: "recent-suffix", Kind: "text", Role: "assistant", Text: strings.Repeat("recent", 100)})
	composer := codexCallComposer{agent: NewAgentExecutor(s, ReservationPort{}), command: LoopCommand{Lane: command.Lane, Run: command.Run}}
	if err := composer.applyActiveWork(t.Context(), &request); err != nil {
		t.Fatal(err)
	}
	item := activeWorkItem(request.Content)
	if item == nil || !strings.Contains(item.Text, "keep source validation") || !strings.Contains(item.Text, "which bounded excerpt") {
		t.Fatal("active work was not protected independently of the recent suffix")
	}
	replacement := activeWorkCall(t, command.Run, command.Request.ID, "replace-active-work", ActiveWorkUpdate{Decisions: []string{"new current decision"}})
	if _, err := s.applyActiveWorkUpdate(t.Context(), command.Lane, replacement); err != nil {
		t.Fatal(err)
	}
	if err := composer.applyActiveWork(t.Context(), &request); err != nil || countActiveWorkItems(request.Content) != 1 || !strings.Contains(activeWorkItem(request.Content).Text, "new current decision") || strings.Contains(activeWorkItem(request.Content).Text, "keep source validation") {
		t.Fatal("active work was not atomically replaced", err)
	}
}

func TestActiveWorkProjectionRejectsStaleInvalidAndOversizedUpdate(t *testing.T) {
	s, command, _ := productionRouteFixture(t)
	accepted := activeWorkCall(t, command.Run, command.Request.ID, "accepted", ActiveWorkUpdate{Decisions: []string{"preserve me"}})
	if _, err := s.applyActiveWorkUpdate(t.Context(), command.Lane, accepted); err != nil {
		t.Fatal(err)
	}
	before, err := s.ContextHead(t.Context(), command.Lane, command.Run)
	if err != nil {
		t.Fatal(err)
	}

	unauthorized := activeWorkCall(t, command.Run, command.Request.ID, "unauthorized", ActiveWorkUpdate{RequiredSources: []ActiveWorkSource{{OriginRun: command.Run, Invocation: command.Request.ID, Call: "missing", Receipt: "missing", OutputDigest: strings.Repeat("a", 64), OriginalSize: 1}}})
	oversized := activeWorkCall(t, command.Run, command.Request.ID, "oversized", ActiveWorkUpdate{Decisions: []string{"bounded"}})
	oversized.ActiveWork.Decisions[0] = strings.Repeat("x", MaxEntryBytes)
	invalidWire, _ := json.Marshal(oversized.ActiveWork)
	if planned := decodePlannedCall(InvocationToolCall{ID: "oversized-wire", Invocation: command.Request.ID, Name: "context.update", Arguments: invalidWire}); planned.Err == nil || planned.Err.Code != ToolCodeInvestigationRequired || planned.Err.Code.Correctable() {
		t.Fatal("invalid active work would permit another provider send")
	}
	tests := []struct {
		name string
		call ToolCall
	}{
		{"stale Context View", activeWorkCall(t, command.Run, "stale-invocation", "stale", ActiveWorkUpdate{Decisions: []string{"replace"}})},
		{"source without current Crew authority", unauthorized},
		{"oversized state", oversized},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := s.applyActiveWorkUpdate(t.Context(), command.Lane, test.call); err == nil {
				t.Fatal("invalid active work accepted")
			}
			after, err := s.ContextHead(t.Context(), command.Lane, command.Run)
			if err != nil || after.ID != before.ID || after.ActiveWork == nil || after.ActiveWork.Digest != before.ActiveWork.Digest {
				t.Fatal("rejected update changed the protected state", err)
			}
		})
	}
}

func TestActiveWorkTextUsesUnicodeCodePointLimit(t *testing.T) {
	if err := validateActiveWorkUpdate(ActiveWorkUpdate{Decisions: []string{strings.Repeat("한", maxActiveWorkText)}}); err != nil {
		t.Fatal("2048 Unicode code points were rejected", err)
	}
	if err := validateActiveWorkUpdate(ActiveWorkUpdate{Decisions: []string{strings.Repeat("한", maxActiveWorkText+1)}}); err == nil {
		t.Fatal("2049 Unicode code points were accepted")
	}
}

func TestActiveWorkProjectionValidatesRequiredSourceVisibility(t *testing.T) {
	_, s := openJournal(t, t.TempDir()+"/active-work-source.sqlite")
	command := manifestFixture(t, s)
	var crew map[string]any
	if err := json.Unmarshal([]byte(command.Crew.content), &crew); err != nil {
		t.Fatal(err)
	}
	crew["Tools"] = []string{"source.read"}
	rawCrew, _ := json.Marshal(crew)
	command.Crew, _ = CaptureCrewMaterial(rawCrew, sha256.Sum256(rawCrew))
	manifest, err := s.Admit(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("durable source body")
	receipt := ToolResult{Run: manifest.ID, Invocation: "source-invocation", Call: "source-call", Status: ToolSucceeded, Output: body, Digest: sha256.Sum256(body), Size: len(body)}
	receiptRaw, _ := json.Marshal(receipt)
	requestDigest := sha256.Sum256([]byte("source request"))
	if _, err = s.db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt,source) VALUES(?,?,?,?,?)`, manifest.ID, receipt.Call, requestDigest[:], receiptRaw, body); err != nil {
		t.Fatal(err)
	}
	invocation := invocationFixture()
	invocation.ID = "current-invocation"
	result := InvocationToolResult{Call: receipt.Call, Invocation: receipt.Invocation, Status: receipt.Status, Output: string(body), Source: receipt.Call, EffectReceipt: "tool/source-call/receipt", Size: uint64(len(body))}
	invocation.Content = append(invocation.Content, InvocationContent{ID: "source-result", Kind: "tool_result", Role: "tool", Result: &result})
	view := ContextView{Run: manifest.ID, ManifestDigest: manifest.Digest, State: "ready", Checkpoint: "checkpoint", RemainingWork: "work", Invocation: &invocation}
	if err = installActiveWorkTestView(t, s, &view); err != nil {
		t.Fatal(err)
	}
	source := ActiveWorkSource{OriginRun: manifest.ID, Invocation: receipt.Invocation, Call: receipt.Call, Receipt: result.EffectReceipt, OutputDigest: fmt.Sprintf("%x", receipt.Digest), OriginalSize: uint64(receipt.Size)}
	call := activeWorkCall(t, manifest.ID, invocation.ID, "source-update", ActiveWorkUpdate{RequiredSources: []ActiveWorkSource{source}})
	if _, err = s.applyActiveWorkUpdate(t.Context(), command.Lane, call); err != nil {
		t.Fatal("visible durable source rejected", err)
	}
	fabricated := source
	fabricated.Call, fabricated.Receipt = "missing-call", "missing-receipt"
	call = activeWorkCall(t, manifest.ID, invocation.ID, "fabricated-source", ActiveWorkUpdate{RequiredSources: []ActiveWorkSource{fabricated}})
	if _, err = s.applyActiveWorkUpdate(t.Context(), command.Lane, call); err == nil {
		t.Fatal("fabricated current-Run source accepted")
	}
	source.OriginRun = "prior-run"
	call = activeWorkCall(t, manifest.ID, invocation.ID, "cross-run", ActiveWorkUpdate{RequiredSources: []ActiveWorkSource{source}})
	if _, err = s.applyActiveWorkUpdate(t.Context(), command.Lane, call); !errors.Is(err, ErrConflict) {
		t.Fatal("cross-Run source did not fail closed before U4", err)
	}
}

func activeWorkCall(t *testing.T, run AgentRunID, invocation, id string, update ActiveWorkUpdate) ToolCall {
	t.Helper()
	if update.Decisions == nil {
		update.Decisions = []string{}
	}
	if update.OpenQuestions == nil {
		update.OpenQuestions = []string{}
	}
	if update.RequiredSources == nil {
		update.RequiredSources = []ActiveWorkSource{}
	}
	raw, err := json.Marshal(update)
	if err != nil {
		t.Fatal(err)
	}
	call, err := decodeNativeTool(InvocationToolCall{ID: id, Invocation: invocation, Name: "context.update", Arguments: raw})
	if err != nil {
		t.Fatal(err)
	}
	call.Run = run
	return call
}

func activeWorkItem(content []InvocationContent) *InvocationContent {
	for i := range content {
		if content[i].ID == activeWorkContentID {
			return &content[i]
		}
	}
	return nil
}

func countActiveWorkItems(content []InvocationContent) int {
	count := 0
	for _, item := range content {
		if item.ID == activeWorkContentID {
			count++
		}
	}
	return count
}

func installActiveWorkTestView(t *testing.T, s *Store, view *ContextView) error {
	t.Helper()
	return s.transaction(t.Context(), func(tx *sql.Tx) error {
		if err := saveContextView(t.Context(), tx, view); err != nil {
			return err
		}
		_, err := tx.ExecContext(t.Context(), `INSERT INTO studio_context_heads(run_id,view_id) VALUES(?,?)`, view.Run, view.ID)
		return err
	})
}
