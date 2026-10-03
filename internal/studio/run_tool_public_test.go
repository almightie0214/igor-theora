package studio

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunToolPublicExactScopeAndPrivacy(t *testing.T) {
	db, store := openJournal(t, filepath.Join(t.TempDir(), "public-detail.sqlite"))
	defer db.Close()
	command := manifestFixture(t, store)
	manifest, err := admitSessionFixture(store, t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	request := codecRequest()
	request.Instructions = []string{"PRIVATE_INSTRUCTION"}
	decoded, err := DecodeCodexInvocation(request, []byte(codecStream()))
	if err != nil {
		t.Fatal(err)
	}
	evidence := DispatchEvidence{Dispatch: "dispatch", Invocation: &InvocationDispatchEvidence{Request: request, Events: decoded.Events, Result: decoded.Result}, OAuth: &OAuthDispatchEvidence{ProtectedPrivate: []byte("PRIVATE_CONTINUATION")}}
	raw, _ := json.Marshal(evidence)
	if _, err = db.Exec(`INSERT INTO studio_http_intents VALUES(?,(SELECT json_object('Kind','studio','Project',project,'Studio',json_object('AgentRun',run_id,'Execution',json_extract(admission,'$.Origin.WorkExecution.RunID'),'Epoch',json_extract(admission,'$.Origin.WorkExecution.Epoch'),'ClaimToken',json_extract(admission,'$.Origin.WorkExecution.ClaimToken'))) FROM studio_runs WHERE run_id=?),?,?)`, evidence.Dispatch, manifest.ID, "PRIVATE_SELECTION", raw); err != nil {
		t.Fatal(err)
	}
	call := decoded.Result.Content[1].Call
	detail, err := store.QueryRunToolPublic(t.Context(), command.Lane, manifest.ID, "dispatch", call.ID)
	if err != nil || detail.Call != call.ID || detail.Name != "workspace.read" || detail.Status != "pending" {
		t.Fatal(detail, err)
	}
	public, _ := json.Marshal(detail)
	for _, private := range []string{"PRIVATE_", "the answer", "Events", "Result", "Request", "arguments", "ProtectedPrivate"} {
		if strings.Contains(string(public), private) {
			t.Fatalf("leaked %s: %s", private, public)
		}
	}
	for _, changed := range []struct {
		run            AgentRunID
		dispatch, call string
	}{{"foreign", "dispatch", call.ID}, {manifest.ID, "foreign", call.ID}, {manifest.ID, "dispatch", "foreign"}} {
		if _, err := store.QueryRunToolPublic(t.Context(), command.Lane, changed.run, changed.dispatch, changed.call); err == nil {
			t.Fatal("foreign identity accepted", changed)
		}
	}
	foreign := command.Lane
	foreign.Room.Project = "foreign"
	if _, err := store.QueryRunToolPublic(t.Context(), foreign, manifest.ID, "dispatch", call.ID); err == nil {
		t.Fatal("foreign project accepted")
	}
}

func TestPublicDetailRemovesSecretsBeforeBounding(t *testing.T) {
	var detail RunToolPublicDetail
	detail.addInput(ToolCall{Tool: "process.run", Executable: "sh", Args: []string{"PRIVATE_ARGV"}})
	detail.addReceipt("process.run", RunLogToolResult{Status: "failed", Error: "Authorization: Bearer PRIVATE_ERROR", Output: `{"exit_code":1,"stdout":"ok\\napi_key=PRIVATE_OUTPUT","stderr":"missing symbol","private_reasoning":"PRIVATE_REASONING"}`})
	raw, _ := json.Marshal(detail)
	if strings.Contains(string(raw), "PRIVATE_") || !strings.Contains(string(raw), "missing symbol") {
		t.Fatal(string(raw))
	}
	text := PublicLogText(strings.Repeat("a", maxPublicDetailBytes+100) + "Authorization: Bearer PRIVATE_LATE")
	if strings.Contains(text, "PRIVATE_LATE") || len(text) > maxPublicDetailBytes+100 {
		t.Fatal(text)
	}
	protected := RunToolPublicDetail{}
	protected.addReceipt("tool.request", RunLogToolResult{Status: "failed", Output: "PRIVATE_AUTHORITY", Error: "PRIVATE_ERROR"})
	if len(protected.Fields) != 0 || protected.Status != "failed" {
		t.Fatal(protected)
	}
}
