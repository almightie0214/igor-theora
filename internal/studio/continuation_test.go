package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestContextResumePreservesUnknownEffect(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "unknown.sqlite")
	db, s := openJournal(t, path)
	c, _ := selectionFixture(t, s, true)
	receipt := ToolResult{Run: c.Run, Invocation: "inv", Call: "pending", Status: ToolEffectUnknown}
	raw, _ := json.Marshal(receipt)
	digest := sha256.Sum256([]byte("intent"))
	if _, err := db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt,source) VALUES(?,?,?,?,?)`, c.Run, receipt.Call, digest[:], raw, []byte{}); err != nil {
		t.Fatal(err)
	}
	cmd := InvocationContextCommand{Lane: c.Lane, Run: c.Run, Checkpoint: "checkpoint", RemainingWork: "remaining", Request: contextInvocationFixture(t, s, c, "retireable")}
	old, err := s.ComposeInvocationContext(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	_, s = openJournal(t, path)
	cmd.Previous = old.ID
	cmd.Request.Content = nil
	v, err := s.ComposeInvocationContext(ctx, cmd)
	if err != nil || v.State != "parked" || v.Reason != string(EffectUnknown) || v.Resumable || len(v.Effects) != 1 || v.Effects[0].Call != "pending" {
		t.Fatalf("unknown lost: %+v %v", v, err)
	}
	effects, err := s.ToolEffects(ctx, c.Lane, c.Run, "", 100)
	if err != nil || effects[0].Status != ToolEffectUnknown {
		t.Fatal("effect changed", err)
	}
	saved, err := s.ContextView(ctx, c.Lane, c.Run, v.ID)
	if err != nil || saved.EnvelopeDigest != v.EnvelopeDigest {
		t.Fatal("view not durable", err)
	}
}

func TestPortableContextResume(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "resume.sqlite")
	db, s := openJournal(t, path)
	c, _ := selectionFixture(t, s, true)
	manifest, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	briefing, _ := json.Marshal(OwnerBriefingEnvelope{Classification: "owner_evidence_not_instructions", Execution: manifest.Admission.Origin.WorkExecution.RunID, AgentRun: c.Run, Evidence: json.RawMessage(`{"Run":"source"}`)})
	cmd := InvocationContextCommand{Lane: c.Lane, Run: c.Run, Checkpoint: "checkpoint", RemainingWork: "finish work", Request: contextInvocationFixture(t, s, c, strings.Repeat("x", 1100000)), Briefing: briefing}
	parked, err := s.ComposeInvocationContext(ctx, cmd)
	if err != nil || parked.Reason != string(ContextCapacityExceeded) || parked.Resumable || parked.Observation.EnvelopeBytes == 0 {
		t.Fatalf("park: %+v %v", parked, err)
	}
	db.Close()
	_, s = openJournal(t, path)
	cmd.Previous = parked.ID
	if _, err = s.ComposeInvocationContext(ctx, cmd); !errors.Is(err, ErrContextUnchanged) {
		t.Fatalf("unchanged resume: %v", err)
	}
	cmd.Request.Content[0].Text = strings.Repeat("y", 1100000)
	if _, err = s.ComposeInvocationContext(ctx, cmd); !errors.Is(err, ErrContextUnchanged) {
		t.Fatalf("cosmetic resume: %v", err)
	}
	cmd.Request.Content = nil
	ready, err := s.ComposeInvocationContext(ctx, cmd)
	if err != nil || ready.State != "ready" || len(ready.Invocation.Instructions) == 0 || !invocationContains(ready.Invocation.Content, "owner_evidence_not_instructions") {
		t.Fatalf("resume: %+v %v", ready, err)
	}
	assertDynamicOwnerBriefing(t, ready.Invocation.Content)
	cmd.Checkpoint = "dropped work"
	if _, err = s.ComposeInvocationContext(ctx, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed protected work: %v", err)
	}
	cmd.Checkpoint = "checkpoint"
	cmd.Request.Scope.Model = "gpt-4.1-mini-2025-04-14"
	if _, err = s.ComposeInvocationContext(ctx, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("route override: %v", err)
	}
	cmd.Lane.Agent = "foreign"
	if _, err = s.ContextView(ctx, cmd.Lane, cmd.Run, ready.ID); err == nil {
		t.Fatal("foreign continuation reused")
	}
}

func invocationContains(content []InvocationContent, wanted string) bool {
	for _, item := range content {
		if strings.Contains(item.Text, wanted) {
			return true
		}
	}
	return false
}

func TestRecoveringComposerAddsCurrentBriefingOnce(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "recovering-briefing.sqlite"))
	selection, _ := selectionFixture(t, s, true)
	manifest, err := s.Manifest(t.Context(), selection.Lane, selection.Run)
	if err != nil {
		t.Fatal(err)
	}
	envelope := OwnerBriefingEnvelope{Classification: "owner_evidence_not_instructions", Execution: manifest.Admission.Origin.WorkExecution.RunID, AgentRun: manifest.ID, Evidence: json.RawMessage(`{"Revision":"current"}`)}
	raw, _ := json.Marshal(envelope)
	composer := codexCallComposer{agent: NewAgentExecutor(s, ExecutionAuthority{}), command: LoopCommand{Lane: selection.Lane, Run: selection.Run, Briefing: raw}}
	request := contextInvocationFixture(t, s, selection, "resume")
	request.ID = "next"
	added, err := composer.applyCurrentBriefing(t.Context(), &request)
	if err != nil || !added || !invocationContains(request.Content, "owner_evidence_not_instructions") {
		t.Fatal(added, err)
	}
	before := len(request.Content)
	if added, err = composer.applyCurrentBriefing(t.Context(), &request); err != nil || added || len(request.Content) != before {
		t.Fatal("briefing duplicated", added, err)
	}
	assertRefreshedBriefingAfterRecovery(t, s, selection, envelope, request.Content)
}

func assertRefreshedBriefingAfterRecovery(t *testing.T, s *Store, selection SelectionCommand, envelope OwnerBriefingEnvelope, content []InvocationContent) {
	t.Helper()
	newEnvelope := envelope
	newEnvelope.Evidence = json.RawMessage(`{"Revision":"newer"}`)
	newRaw, _ := json.Marshal(newEnvelope)
	reopened := codexCallComposer{agent: NewAgentExecutor(s, ExecutionAuthority{}), command: LoopCommand{Lane: selection.Lane, Run: selection.Run, Briefing: newRaw}}
	next := contextInvocationFixture(t, s, selection, "resume")
	next.ID = "next"
	head := ContextView{Invocation: &InvocationRequest{ID: "next", Content: append([]InvocationContent(nil), content...)}}
	if _, err := reopened.restorePreparedInvocation(t.Context(), &next, head); err != nil || reopened.briefingApplied || reopened.briefingSkip != "next" || !invocationContains(next.Content, `"Revision":"current"`) || invocationContains(next.Content, `"Revision":"newer"`) {
		t.Fatal("durable prepared briefing was not reused", err)
	}
	next.ID = "later"
	if added, err := reopened.applyCurrentBriefing(t.Context(), &next); err != nil || !added || !invocationContains(next.Content, `"Revision":"newer"`) || !invocationContains(next.Content, `"Revision":"current"`) || countContentID(next.Content, OwnerBriefingContentID) != 2 {
		t.Fatal("refreshed briefing did not reach first new invocation", added, err)
	}
	cleared := codexCallComposer{agent: NewAgentExecutor(s, ExecutionAuthority{}), command: LoopCommand{Lane: selection.Lane, Run: selection.Run}}
	if changed, err := cleared.applyCurrentBriefing(t.Context(), &next); err != nil || changed || countContentID(next.Content, OwnerBriefingContentID) != 2 {
		t.Fatal("absence of new briefing changed history", changed, err)
	}
}

func TestRecoveringComposerReusesInitialPreparedBriefing(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "initial-briefing.sqlite"))
	selection, _ := selectionFixture(t, s, true)
	manifest, err := s.Manifest(t.Context(), selection.Lane, selection.Run)
	if err != nil {
		t.Fatal(err)
	}
	current := OwnerBriefingEnvelope{Classification: "owner_evidence_not_instructions", Execution: manifest.Admission.Origin.WorkExecution.RunID, AgentRun: manifest.ID, Evidence: json.RawMessage(`{"Revision":"current"}`)}
	newer := current
	newer.Evidence = json.RawMessage(`{"Revision":"newer"}`)
	raw, _ := json.Marshal(current)
	newRaw, _ := json.Marshal(newer)
	initial := contextInvocationFixture(t, s, selection, "resume")
	initial.ID = "initial"
	initial.Content = append(initial.Content, InvocationContent{ID: OwnerBriefingContentID, Kind: "text", Role: "user", Text: string(raw)})
	composer := codexCallComposer{agent: NewAgentExecutor(s, ExecutionAuthority{}), command: LoopCommand{Lane: selection.Lane, Run: selection.Run, Briefing: newRaw}}
	rebuilt := contextInvocationFixture(t, s, selection, "resume")
	rebuilt.ID = "initial"
	restored, err := composer.restorePreparedInvocation(t.Context(), &rebuilt, ContextView{Invocation: &initial})
	if err != nil || !restored || composer.briefingApplied || composer.briefingSkip != "initial" || !invocationContains(rebuilt.Content, `"Revision":"current"`) || invocationContains(rebuilt.Content, `"Revision":"newer"`) {
		t.Fatal("initial prepared invocation was recomposed", restored, err)
	}
	rebuilt.ID = "later"
	if added, err := composer.applyCurrentBriefing(t.Context(), &rebuilt); err != nil || !added || !invocationContains(rebuilt.Content, `"Revision":"newer"`) || !invocationContains(rebuilt.Content, `"Revision":"current"`) || countContentID(rebuilt.Content, OwnerBriefingContentID) != 2 {
		t.Fatal("current briefing did not follow prepared invocation", added, err)
	}
}

func countContentID(content []InvocationContent, id string) int {
	count := 0
	for _, item := range content {
		if item.ID == id || strings.HasPrefix(item.ID, id+"-") {
			count++
		}
	}
	return count
}

func assertDynamicOwnerBriefing(t *testing.T, content []InvocationContent) {
	t.Helper()
	if countContentID(content, OwnerBriefingContentID) != 1 {
		t.Fatal("owner briefing was not composed as one dynamic item")
	}
	for _, item := range content {
		if strings.HasPrefix(item.ID, "protected-context-") && strings.Contains(item.Text, "owner_evidence_not_instructions") {
			t.Fatal("owner briefing was placed in the View-stable protected base")
		}
	}
}

func contextInvocationFixture(t *testing.T, s *Store, c SelectionCommand, text string) InvocationRequest {
	t.Helper()
	r := codecRequest()
	manifest, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	r.Session = manifest.Admission.Session
	a, err := s.Account(context.Background(), "account-a")
	if err != nil {
		t.Fatal(err)
	}
	r.Scope.Principal = a.PrincipalRef
	r.Scope.Model = "gpt-4.1-2025-04-14"
	r.RouteRevision = "catalog-account-a"
	r.OutputContract = "findings_and_verdict"
	r.Required = []Capability{Text, NativeTools}
	r.Tools, err = s.InvocationTools(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	r.Content[0].Text = text
	return r
}
