package studio

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestActiveWorkProjectionAppliesRevisionedDeltas(t *testing.T) {
	s, command, _ := productionRouteFixture(t)
	assertInitialActiveWorkProjection(t, s, command)
	firstCall, receipt, firstHead := installCompleteActiveWork(t, s, command)
	thirdHead := applyActiveWorkDecisionRoundTrip(t, s, command, firstHead)
	assertActiveWorkResolveAndReopen(t, s, command, thirdHead)
	assertActiveWorkReplay(t, s, command, firstCall, receipt)
}

func assertInitialActiveWorkProjection(t *testing.T, s *Store, command CodexDispatchCommand) {
	t.Helper()
	tools, err := s.InvocationTools(t.Context(), command.Lane, command.Run)
	if err != nil || !slices.ContainsFunc(tools, func(tool InvocationToolDefinition) bool { return tool.Name == "context.update" }) {
		t.Fatal("stable context.update control missing", err)
	}
	request := cloneInvocationRequest(command.Request)
	if err = protectActiveWork(&request, nil); err != nil {
		t.Fatal(err)
	}
	var projected struct {
		ActiveWork ActiveWork `json:"active_work"`
	}
	if json.Unmarshal([]byte(request.Content[len(request.Content)-1].Text), &projected) != nil || projected.ActiveWork.Revision != initialActiveWorkRevision {
		t.Fatal("runtime did not project the initial expected revision")
	}
}

func installCompleteActiveWork(t *testing.T, s *Store, command CodexDispatchCommand) (ToolCall, string, ContextView) {
	t.Helper()
	first := emptyActiveWorkUpdate(initialActiveWorkRevision)
	first.Decisions = []ActiveWorkChange{{Operation: "add", ID: "choice", Value: "A"}, {Operation: "add", ID: "stable", Value: "keep"}}
	first.Questions = []ActiveWorkChange{{Operation: "add", ID: "proposal", Value: "consider B?"}}
	first.ObservedState = []ActiveWorkChange{{Operation: "add", ID: "candidate", Value: "candidate uses A"}}
	first.Verification = []ActiveWorkChange{{Operation: "add", ID: "focused", Value: "focused test passed"}}
	first.Unverified = []ActiveWorkChange{{Operation: "add", ID: "live", Value: "live behavior"}}
	first.RemainingWork = []ActiveWorkChange{{Operation: "add", ID: "review", Value: "review candidate"}}
	first.PendingInput = []ActiveWorkChange{{Operation: "add", ID: "correction", Value: "await correction"}}
	first.Pins = []ActiveWorkChange{{Operation: "add", ID: "dispatch", Value: "dispatch-1"}}
	firstCall := activeWorkCall(t, command.Run, command.Request.ID, "state-a", first)
	turn, err := s.consumeNativeCalls(t.Context(), command.Lane, command.Run, "response-1", []plannedNativeCall{{Call: firstCall, Wire: InvocationToolCall{ID: firstCall.ID, Invocation: firstCall.Invocation, Name: firstCall.Tool}}}, nil, InvocationTurn{})
	if err != nil || len(turn.Content) != 1 || len(turn.calls) != 0 || turn.Content[0].Result == nil {
		t.Fatal("context update was not consumed as a runtime control", err)
	}
	firstHead := activeWorkHead(t, s, command)
	assertActiveWorkDecision(t, firstHead.ActiveWork.State.Decisions, "choice", "A")
	assertActiveWorkDecision(t, firstHead.ActiveWork.State.Decisions, "stable", "keep")
	if firstHead.ActiveWork.Revision == initialActiveWorkRevision || firstHead.ActiveWork.State.Pins[0].Revision != firstHead.ActiveWork.Revision {
		t.Fatal("runtime revision was not issued or attached to the pin")
	}
	return firstCall, turn.Content[0].Result.EffectReceipt, firstHead
}

func applyActiveWorkDecisionRoundTrip(t *testing.T, s *Store, command CodexDispatchCommand, firstHead ContextView) ContextView {
	t.Helper()
	second := emptyActiveWorkUpdate(firstHead.ActiveWork.Revision)
	second.Decisions = []ActiveWorkChange{{Operation: "replace", ID: "choice", Value: "B"}}
	secondCall := activeWorkCall(t, command.Run, command.Request.ID, "state-b", second)
	if _, err := s.applyActiveWorkUpdate(t.Context(), command.Lane, secondCall); err != nil {
		t.Fatal(err)
	}
	secondHead := activeWorkHead(t, s, command)
	assertActiveWorkDecision(t, secondHead.ActiveWork.State.Decisions, "choice", "B")
	assertActiveWorkDecision(t, secondHead.ActiveWork.State.Decisions, "stable", "keep")
	assertActiveWorkEntry(t, secondHead.ActiveWork.State.PendingInput, "correction", "await correction")

	third := emptyActiveWorkUpdate(secondHead.ActiveWork.Revision)
	third.Decisions = []ActiveWorkChange{{Operation: "replace", ID: "choice", Value: "A"}}
	thirdCall := activeWorkCall(t, command.Run, command.Request.ID, "state-a-again", third)
	if _, err := s.applyActiveWorkUpdate(t.Context(), command.Lane, thirdCall); err != nil {
		t.Fatal(err)
	}
	thirdHead := activeWorkHead(t, s, command)
	if thirdHead.ActiveWork.Digest != firstHead.ActiveWork.Digest || thirdHead.ActiveWork.Revision == firstHead.ActiveWork.Revision {
		t.Fatal("A to B to A aliased the accepted-state revision")
	}
	return thirdHead
}

func assertActiveWorkResolveAndReopen(t *testing.T, s *Store, command CodexDispatchCommand, thirdHead ContextView) {
	t.Helper()
	final := emptyActiveWorkUpdate(thirdHead.ActiveWork.Revision)
	final.Decisions = []ActiveWorkChange{{Operation: "revoke", ID: "choice"}}
	final.Questions = []ActiveWorkChange{{Operation: "resolve", ID: "proposal"}}
	if _, err := s.applyActiveWorkUpdate(t.Context(), command.Lane, activeWorkCall(t, command.Run, command.Request.ID, "resolve", final)); err != nil {
		t.Fatal(err)
	}
	resolved := activeWorkHead(t, s, command)
	if !activeWorkDecision(resolved.ActiveWork.State.Decisions, "choice").Revoked || !activeWorkQuestion(resolved.ActiveWork.State.Questions, "proposal").Resolved {
		t.Fatal("explicit revoke or resolve was not retained")
	}
	reopen := emptyActiveWorkUpdate(resolved.ActiveWork.Revision)
	reopen.Questions = []ActiveWorkChange{{Operation: "reopen", ID: "proposal"}}
	if _, err := s.applyActiveWorkUpdate(t.Context(), command.Lane, activeWorkCall(t, command.Run, command.Request.ID, "reopen", reopen)); err != nil {
		t.Fatal(err)
	}
	if activeWorkQuestion(activeWorkHead(t, s, command).ActiveWork.State.Questions, "proposal").Resolved {
		t.Fatal("question did not reopen")
	}
	current := activeWorkHead(t, s, command)
	cleanup := emptyActiveWorkUpdate(current.ActiveWork.Revision)
	cleanup.RemainingWork = []ActiveWorkChange{{Operation: "revoke", ID: "review"}}
	cleanup.Pins = []ActiveWorkChange{{Operation: "replace", ID: "dispatch", Value: "dispatch-2"}}
	if _, err := s.applyActiveWorkUpdate(t.Context(), command.Lane, activeWorkCall(t, command.Run, command.Request.ID, "cleanup", cleanup)); err != nil {
		t.Fatal(err)
	}
	cleaned := activeWorkHead(t, s, command)
	if len(cleaned.ActiveWork.State.RemainingWork) != 0 || len(cleaned.ActiveWork.State.Pins) != 1 || cleaned.ActiveWork.State.Pins[0].Value != "dispatch-2" || cleaned.ActiveWork.State.Pins[0].Revision != cleaned.ActiveWork.Revision {
		t.Fatal("ordinary entry or pin delta did not apply", cleaned.ActiveWork.State)
	}
}

func TestActiveWorkProjectionRejectsStaleWritersAtomically(t *testing.T) {
	s, command, _ := productionRouteFixture(t)
	left := emptyActiveWorkUpdate(initialActiveWorkRevision)
	left.Decisions = []ActiveWorkChange{{Operation: "add", ID: "writer", Value: "left"}}
	right := emptyActiveWorkUpdate(initialActiveWorkRevision)
	right.Decisions = []ActiveWorkChange{{Operation: "add", ID: "writer", Value: "right"}}
	calls := []ToolCall{
		activeWorkCall(t, command.Run, command.Request.ID, "left-writer", left),
		activeWorkCall(t, command.Run, command.Request.ID, "right-writer", right),
	}
	errs := make([]error, len(calls))
	var wg sync.WaitGroup
	for i := range calls {
		wg.Go(func() { _, errs[i] = s.applyActiveWorkUpdate(t.Context(), command.Lane, calls[i]) })
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) || errs[0] != nil && !errors.Is(errs[0], ErrConflict) || errs[1] != nil && !errors.Is(errs[1], ErrConflict) {
		t.Fatal("same-revision writers did not produce one winner", errs)
	}
	head := activeWorkHead(t, s, command)
	got := activeWorkDecision(head.ActiveWork.State.Decisions, "writer").Value
	if got != "left" && got != "right" {
		t.Fatal("winning state missing", got)
	}
	var views, updates, effects int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM studio_context_views WHERE run_id=?`, command.Run).Scan(&views); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM studio_active_work_updates WHERE run_id=?`, command.Run).Scan(&updates); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM studio_tool_calls WHERE run_id=?`, command.Run).Scan(&effects); err != nil || views != 2 || updates != 1 || effects != 0 {
		t.Fatal("stale writer changed durable state or created a Tool effect", views, updates, effects, err)
	}
}

func TestActiveWorkProjectionRejectsMalformedDeltaWithoutChangingHead(t *testing.T) {
	s, command, _ := productionRouteFixture(t)
	valid := emptyActiveWorkUpdate(initialActiveWorkRevision)
	valid.Decisions = []ActiveWorkChange{{Operation: "add", ID: "preserved", Value: "keep"}}
	if _, err := s.applyActiveWorkUpdate(t.Context(), command.Lane, activeWorkCall(t, command.Run, command.Request.ID, "accepted", valid)); err != nil {
		t.Fatal(err)
	}
	before := activeWorkHead(t, s, command)
	for _, test := range malformedActiveWorkUpdates(before.ActiveWork.Revision) {
		t.Run(test.name, func(t *testing.T) {
			call := ToolCall{Run: command.Run, Invocation: command.Request.ID, ID: "reject-" + strings.ReplaceAll(test.name, " ", "-"), Tool: "context.update", ActiveWork: test.update}
			if _, err := s.applyActiveWorkUpdate(t.Context(), command.Lane, call); err == nil {
				t.Fatal("malformed update accepted")
			}
			after := activeWorkHead(t, s, command)
			if after.ID != before.ID || after.ActiveWork.Revision != before.ActiveWork.Revision || after.ActiveWork.Digest != before.ActiveWork.Digest {
				t.Fatal("rejected update changed current state")
			}
		})
	}
	assertStaleActiveWorkResponseRejected(t, s, command, before)
	assertLegacyActiveWorkContractRemoved(t, command)
}

func malformedActiveWorkUpdates(revision string) []struct {
	name   string
	update ActiveWorkUpdate
} {
	return []struct {
		name   string
		update ActiveWorkUpdate
	}{
		{"malformed revision", func() ActiveWorkUpdate {
			u := emptyActiveWorkUpdate("bad")
			u.Decisions = []ActiveWorkChange{{Operation: "add", ID: "x", Value: "x"}}
			return u
		}()},
		{"unknown operation", func() ActiveWorkUpdate {
			u := emptyActiveWorkUpdate(revision)
			u.Decisions = []ActiveWorkChange{{Operation: "merge", ID: "x", Value: "x"}}
			return u
		}()},
		{"duplicate ID", func() ActiveWorkUpdate {
			u := emptyActiveWorkUpdate(revision)
			u.Decisions = []ActiveWorkChange{{Operation: "add", ID: "x", Value: "x"}, {Operation: "add", ID: "x", Value: "again"}}
			return u
		}()},
		{"oversized text", func() ActiveWorkUpdate {
			u := emptyActiveWorkUpdate(revision)
			u.ObservedState = []ActiveWorkChange{{Operation: "add", ID: "x", Value: strings.Repeat("한", maxActiveWorkText+1)}}
			return u
		}()},
		{"invalid source", func() ActiveWorkUpdate {
			u := emptyActiveWorkUpdate(revision)
			u.RequiredSources = []ActiveWorkSourceChange{{Operation: "add", ID: "source", Value: &ActiveWorkSource{Call: "missing"}}}
			return u
		}()},
	}
}

func assertStaleActiveWorkResponseRejected(t *testing.T, s *Store, command CodexDispatchCommand, before ContextView) {
	t.Helper()
	stale := emptyActiveWorkUpdate(before.ActiveWork.Revision)
	stale.ObservedState = []ActiveWorkChange{{Operation: "add", ID: "old-response", Value: "must stay evidence only"}}
	staleCall := ToolCall{Run: command.Run, Invocation: "older-invocation", ID: "older-response", Tool: "context.update", ActiveWork: stale}
	if _, err := s.applyActiveWorkUpdate(t.Context(), command.Lane, staleCall); !errors.Is(err, ErrConflict) {
		t.Fatal("older response updated current state", err)
	}
	var updates, effects int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM studio_active_work_updates WHERE run_id=?`, command.Run).Scan(&updates); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM studio_tool_calls WHERE run_id=?`, command.Run).Scan(&effects); err != nil || updates != 1 || effects != 0 {
		t.Fatal("rejected updates created durable state or Tool effects", updates, effects, err)
	}
}

func assertLegacyActiveWorkContractRemoved(t *testing.T, command CodexDispatchCommand) {
	t.Helper()
	legacy := []byte(`{"decisions":["legacy"],"open_questions":[],"next_judgment":"","required_sources":[]}`)
	if planned := decodePlannedCall(InvocationToolCall{ID: "legacy", Invocation: command.Request.ID, Name: "context.update", Arguments: legacy}); planned.Err == nil {
		t.Fatal("legacy whole-list contract remains executable")
	}
	definitions := nativeToolDefinitions([]string{"context.update"})
	schema := string(definitions[0].Schema)
	if !strings.Contains(schema, "expected_state_revision") || strings.Contains(schema, "open_questions") || strings.Contains(schema, "next_judgment") {
		t.Fatal("context.update exposed more than the current delta contract", schema)
	}
}

func TestActiveWorkProjectionValidatesAndPreservesRequiredSources(t *testing.T) {
	_, s := openJournal(t, t.TempDir()+"/active-work-source.sqlite")
	command := manifestFixture(t, s)
	var crew map[string]any
	if err := json.Unmarshal([]byte(command.Crew.content), &crew); err != nil {
		t.Fatal(err)
	}
	crew["Tools"] = []string{"source.read"}
	rawCrew, _ := json.Marshal(crew)
	command.Crew, _ = CaptureCrewMaterial(rawCrew, sha256.Sum256(rawCrew))
	manifest, err := admitSessionFixture(s, t.Context(), command)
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
	add := emptyActiveWorkUpdate(initialActiveWorkRevision)
	add.RequiredSources = []ActiveWorkSourceChange{{Operation: "add", ID: "evidence", Value: &source}}
	if _, err = s.applyActiveWorkUpdate(t.Context(), command.Lane, activeWorkCall(t, manifest.ID, invocation.ID, "source-update", add)); err != nil {
		t.Fatal("visible durable source rejected", err)
	}
	head := activeWorkHead(t, s, CodexDispatchCommand{Lane: command.Lane, Run: manifest.ID})
	omit := emptyActiveWorkUpdate(head.ActiveWork.Revision)
	omit.ObservedState = []ActiveWorkChange{{Operation: "add", ID: "candidate", Value: "observed"}}
	if _, err = s.applyActiveWorkUpdate(t.Context(), command.Lane, activeWorkCall(t, manifest.ID, invocation.ID, "source-preserved", omit)); err != nil {
		t.Fatal(err)
	}
	if got := activeWorkHead(t, s, CodexDispatchCommand{Lane: command.Lane, Run: manifest.ID}).ActiveWork.State.RequiredSources; len(got) != 1 || got[0].ID != "evidence" {
		t.Fatal("omitted required source was not preserved", got)
	}
	preserved := activeWorkHead(t, s, CodexDispatchCommand{Lane: command.Lane, Run: manifest.ID})
	fabricated := source
	fabricated.Call, fabricated.Receipt = "missing-call", "missing-receipt"
	replace := emptyActiveWorkUpdate(preserved.ActiveWork.Revision)
	replace.RequiredSources = []ActiveWorkSourceChange{{Operation: "replace", ID: "evidence", Value: &fabricated}}
	if _, err = s.applyActiveWorkUpdate(t.Context(), command.Lane, activeWorkCall(t, manifest.ID, invocation.ID, "fabricated-source", replace)); err == nil {
		t.Fatal("fabricated source binding accepted")
	}
	after := activeWorkHead(t, s, CodexDispatchCommand{Lane: command.Lane, Run: manifest.ID})
	if after.ID != preserved.ID || after.ActiveWork.Revision != preserved.ActiveWork.Revision {
		t.Fatal("rejected source binding changed current state")
	}
	revoke := emptyActiveWorkUpdate(after.ActiveWork.Revision)
	revoke.RequiredSources = []ActiveWorkSourceChange{{Operation: "revoke", ID: "evidence"}}
	if _, err = s.applyActiveWorkUpdate(t.Context(), command.Lane, activeWorkCall(t, manifest.ID, invocation.ID, "revoke-source", revoke)); err != nil {
		t.Fatal(err)
	}
	if got := activeWorkHead(t, s, CodexDispatchCommand{Lane: command.Lane, Run: manifest.ID}).ActiveWork.State.RequiredSources; len(got) != 0 {
		t.Fatal("required source revoke did not apply", got)
	}
}

func TestActiveWorkTextUsesUnicodeCodePointLimit(t *testing.T) {
	valid := emptyActiveWorkUpdate(initialActiveWorkRevision)
	valid.ObservedState = []ActiveWorkChange{{Operation: "add", ID: "unicode", Value: strings.Repeat("한", maxActiveWorkText)}}
	if err := validateActiveWorkUpdate(valid); err != nil {
		t.Fatal("2048 Unicode code points were rejected", err)
	}
	valid.ObservedState[0].Value += "한"
	if err := validateActiveWorkUpdate(valid); err == nil {
		t.Fatal("2049 Unicode code points were accepted")
	}
}

func emptyActiveWorkUpdate(revision string) ActiveWorkUpdate {
	return ActiveWorkUpdate{
		ExpectedRevision: revision,
		Decisions:        []ActiveWorkChange{}, Questions: []ActiveWorkChange{}, ObservedState: []ActiveWorkChange{},
		Verification: []ActiveWorkChange{}, Unverified: []ActiveWorkChange{}, RemainingWork: []ActiveWorkChange{},
		PendingInput: []ActiveWorkChange{}, Pins: []ActiveWorkChange{}, RequiredSources: []ActiveWorkSourceChange{},
	}
}

func activeWorkCall(t *testing.T, run AgentRunID, invocation, id string, update ActiveWorkUpdate) ToolCall {
	t.Helper()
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

func activeWorkHead(t *testing.T, s *Store, command CodexDispatchCommand) ContextView {
	t.Helper()
	head, err := s.ContextHead(t.Context(), command.Lane, command.Run)
	if err != nil || head.ActiveWork == nil {
		t.Fatal("active work head missing", err)
	}
	return head
}

func assertActiveWorkEntry(t *testing.T, entries []ActiveWorkEntry, id, value string) {
	t.Helper()
	entry := activeWorkEntry(entries, id)
	if entry == nil || entry.Value != value {
		t.Fatal("active work entry missing", id, value, entries)
	}
}

func assertActiveWorkDecision(t *testing.T, entries []ActiveWorkDecision, id, value string) {
	t.Helper()
	entry := activeWorkDecision(entries, id)
	if entry.ID == "" || entry.Value != value || entry.Revoked {
		t.Fatal("active work decision missing", id, value, entries)
	}
}

func assertActiveWorkReplay(t *testing.T, s *Store, command CodexDispatchCommand, call ToolCall, receipt string) {
	t.Helper()
	var before int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM studio_context_views WHERE run_id=?`, command.Run).Scan(&before); err != nil {
		t.Fatal(err)
	}
	replayed, err := s.consumeNativeCalls(t.Context(), command.Lane, command.Run, "response-1", []plannedNativeCall{{Call: call}}, nil, InvocationTurn{})
	if err != nil || len(replayed.Content) != 1 || replayed.Content[0].Result == nil || replayed.Content[0].Result.EffectReceipt != receipt {
		t.Fatal("exact replay changed its receipt", err)
	}
	var after, effects int
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM studio_context_views WHERE run_id=?`, command.Run).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM studio_tool_calls WHERE run_id=? AND call_id=?`, command.Run, call.ID).Scan(&effects); err != nil || after != before || effects != 0 {
		t.Fatal("exact replay duplicated state or created a Tool effect", err, before, after, effects)
	}
}

func activeWorkDecision(entries []ActiveWorkDecision, id string) ActiveWorkDecision {
	for _, entry := range entries {
		if entry.ID == id {
			return entry
		}
	}
	return ActiveWorkDecision{}
}

func activeWorkQuestion(entries []ActiveWorkQuestion, id string) ActiveWorkQuestion {
	for _, entry := range entries {
		if entry.ID == id {
			return entry
		}
	}
	return ActiveWorkQuestion{}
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
