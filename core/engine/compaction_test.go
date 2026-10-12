package engine

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestCompactionFailureFailsRun(t *testing.T) {
	// Sequential: The second attempt inherits the first failed compaction's worktree and history.
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	f.deps.Limits.MaxAttempts = 2
	f.e = New(f.deps)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if strings.Contains(req.Items[0].Text, "# Previous attempt") && !strings.Contains(req.Items[0].Text, "Inherited worktree:") {
			t.Error("prior attempt lacks inherited worktree")
		}
		resp := response(toolCall("write_file", map[string]any{"path": "base.txt", "content": "changed\n"}))
		resp.Usage.Input = f.deps.Roles.Implementer.ContextTokens/2 + 1
		resp.Usage.CachedInput = resp.Usage.Input
		return resp, nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	task := f.task("t1")
	if task.Attempt != 2 || task.BlockedReason != "compaction_failed" {
		t.Fatalf("task=%+v", task)
	}
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 2 {
		t.Fatalf("runs=%+v", runs)
	}
	for _, run := range runs {
		if run.Failure != graph.CompactionFailed || run.Status != "failed" {
			t.Fatalf("run=%+v", run)
		}
		var result struct {
			SalvagePatch string `json:"salvage_patch"`
		}
		if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
			t.Fatal(err)
		}
		patch, err := os.ReadFile(result.SalvagePatch)
		if err != nil || !strings.Contains(string(patch), "+changed") {
			t.Fatalf("salvage=%q error=%v", patch, err)
		}
	}
	if f.provider.count("t1/implementer") != 2 {
		t.Fatal("failed compaction retried a request")
	}
}

func TestCompactionBudgetCarryAndConversation(t *testing.T) {
	t.Parallel()
	request := codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: "packet"}}}
	mainResponse := response(codex.Item{Kind: "message", Role: "assistant", Text: "work"})
	mainResponse.Usage = codex.Usage{Input: 100, CachedInput: 10, Output: 2}
	delta := codex.Request{Instructions: agent.CheckpointInstructions, Items: []codex.Item{{Kind: "message", Role: "user", Text: "removed"}}}
	deltaResponse := response(codex.Item{Kind: "message", Role: "assistant", Text: `{}`})
	deltaResponse.Usage = codex.Usage{Input: 500, Output: 3}
	events := []store.Event{}
	for _, entry := range []struct {
		kind  string
		value any
	}{{agent.ModelRequest, request}, {agent.ModelResponse, mainResponse}, {agent.ModelRequest, delta}, {agent.ModelResponse, deltaResponse}} {
		data, err := json.Marshal(entry.value)
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, store.Event{Kind: entry.kind, Payload: string(data)})
	}
	conversation, found, err := conversationFromEvents(events)
	if err != nil || !found || len(conversation.Items) != 2 || conversation.Items[0].Text != "packet" || conversation.Items[1].Text != "work" {
		t.Fatalf("conversation=%+v found=%t error=%v", conversation, found, err)
	}
	after := mainResponse
	after.Usage = codex.Usage{Input: 400, Output: 5}
	final := mainResponse
	final.Usage = codex.Usage{Input: 30, CachedInput: 10, Output: 7}
	for _, value := range []any{request, after, request, final} {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		kind := agent.ModelResponse
		if _, ok := value.(codex.Request); ok {
			kind = agent.ModelRequest
		}
		events = append(events, store.Event{Kind: kind, Payload: string(data)})
	}
	for _, continued := range []bool{false, true} {
		spent, _, err := implementSpent(store.Run{}, events, continued)
		want := 127
		if continued {
			want = 37
		}
		if err != nil || spent != want {
			t.Fatalf("continued=%t spent=%d want=%d error=%v", continued, spent, want, err)
		}
	}
}
