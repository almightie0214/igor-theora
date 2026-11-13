package agent

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
)

func TestChatTurn(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	path := filepath.Join(folder, "note.txt")
	assistantDisk(t, path, "before")
	args, err := json.Marshal(map[string]any{"path": path, "content": "after", "reason": "requested edit"})
	if err != nil {
		t.Fatal(err)
	}
	s, p := testSpec(t, response(
		call("write_file", string(args)),
		call("run", `{"argv":["inspect","note.txt"],"reason":"requested inspection"}`),
		call("save_draft", `{"design":"saved design","goal":{"id":"draft"}}`)),
		response(call("reply", `{"text":"done"}`)))
	s.Role = "designer"
	s.Assistant = newAssistantLoop(t, folder).spec.Assistant
	s.Assistant.ProjectDir = folder
	s.Assistant.Policy.Rules = []AssistantRule{{Kind: "run", Target: []string{"inspect"}, Action: "ask"}}
	asked, executed := 0, 0
	s.Assistant.Ask = func(_ context.Context, ask AssistantAsk) string {
		asked++
		if ask.Kind != "run" || ask.Cwd != folder || strings.Join(ask.Argv, " ") != "inspect note.txt" || ask.Reason != "requested inspection" {
			t.Fatal(ask)
		}
		return "allow"
	}
	s.executor = &scriptedExecutor{run: func(_ context.Context, cwd string, argv []string, opts gate.Options) (gate.CommandResult, error) {
		executed++
		if cwd != folder || !opts.LowIntegrity || strings.Join(argv, " ") != "inspect note.txt" {
			t.Fatal(cwd, argv, opts)
		}
		return gate.CommandResult{Stdout: []byte("inspected")}, nil
	}}
	draft := &draftRecorder{}
	s.Design = draft
	result, err := Run(context.Background(), s)
	if err != nil || result.Reply == nil || result.Reply.Text != "done" || asked != 1 || executed != 1 || len(p.requests) != 2 {
		t.Fatal(result, err, asked, executed, len(p.requests))
	}
	assistantContents(t, path, "after")
	if len(draft.arguments) != 1 || draft.arguments[0].Design == nil || *draft.arguments[0].Design != "saved design" {
		t.Fatal(draft.arguments)
	}
	assertAnsweredCalls(t, result.Conversation.Items)
	if skipped, err := RestoreAssistantTurn(s.Assistant.UndoDir); err != nil || len(skipped) != 0 {
		t.Fatal(skipped, err)
	}
	assistantContents(t, path, "before")
}
