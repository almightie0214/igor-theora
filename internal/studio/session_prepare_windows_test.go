package studio

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
)

func TestSessionPrepareRestoresExactThenAppendsNewInput(t *testing.T) {
	store, command, port := productionRouteSetup(t, false)
	loop := LoopCommand{Lane: command.Lane, Run: command.Run, Progress: ProgressPolicy{Revision: "session-prepare", WindowSteps: 10}, CodexComposition: true}
	if _, fresh, err := store.beginLoop(t.Context(), loop); err != nil || !fresh {
		t.Fatal(fresh, err)
	}
	first := fmt.Sprintf("%s-inv-1", command.Run)
	selected, _, err := store.SelectCall(t.Context(), SelectionCommand{Lane: command.Lane, Run: command.Run, Invocation: first, Dispatch: first + "-http"})
	if err != nil {
		t.Fatal(err)
	}
	request, err := store.ComposeCodexRequest(t.Context(), command.Lane, command.Run, selected, CodexRequestInput{Content: []InvocationContent{{ID: "initial", Kind: "text", Role: "user", Text: "produce CSV"}}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := store.ComposeInvocationContext(t.Context(), InvocationContextCommand{Lane: command.Lane, Run: command.Run, Checkpoint: "checkpoint", RemainingWork: "work", Request: request})
	if err != nil {
		t.Fatal(err)
	}
	loop, err = store.bindCodexLoop(t.Context(), loop, view)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := store.Manifest(t.Context(), command.Lane, command.Run)
	if err != nil {
		t.Fatal(err)
	}
	loop.Briefing, _ = json.Marshal(OwnerBriefingEnvelope{Classification: "owner_evidence_not_instructions", Execution: manifest.Admission.Origin.WorkExecution.RunID, AgentRun: command.Run, Evidence: json.RawMessage(`{"requirement":"JSON"}`)})
	composer := codexCallComposer{agent: NewAgentExecutor(store, port), command: loop, view: view, recovering: true}
	restored := cloneInvocationRequest(*view.Invocation)
	restored.Content[0].Text = "must not replace prepared input"
	if err = composer.prepare(t.Context(), &restored); err != nil || !reflect.DeepEqual(restored, *view.Invocation) {
		t.Fatal("prepared request changed", err)
	}
	before := cloneInvocationRequest(restored)
	restored.ID = fmt.Sprintf("%s-inv-2", command.Run)
	if err = composer.prepare(t.Context(), &restored); err != nil {
		t.Fatal("next preparation", err)
	}
	if !reflect.DeepEqual(before.Content, restored.Content[:len(before.Content)]) || !invocationContains(restored.Content, `"requirement":"JSON"`) {
		t.Fatal("fresh input was lost or rewrote the delivered prefix")
	}
	assertSessionCallIdentity(t, before, restored)
}

func assertSessionCallIdentity(t *testing.T, before, restored InvocationRequest) {
	t.Helper()
	if before.Session == "" || restored.Session != before.Session || restored.ID == before.ID {
		t.Fatal("session and invocation identities were conflated")
	}
}
