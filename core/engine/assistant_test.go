package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func newAssistantFixture(t *testing.T) (*fixture, int64) {
	f := newDesignFixture(t, nil)
	for _, name := range []string{"agent.md", "tools.md"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "roles", "assistant", name))
		if err != nil {
			t.Fatal(err)
		}
		f.write(filepath.Join(".theora", "roles", "assistant", name), string(data))
	}
	f.write(".theora/config/theora.json", `{"assistant":{"mode":"sandbox","folders":[],"rules":[],"detect_threshold":0.8}}`)
	chat, err := f.db.AssistantChat(f.ctx, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	return f, chat
}

func queueAssistant(t *testing.T, f *fixture, chat int64, text string) store.DesignTurn {
	d, err := f.db.AcceptDesignTurn(f.ctx, chat, store.DesignTurnInput{Text: text}, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	return d.DesignTurn
}

func TestAssistantTurn(t *testing.T) {
	t.Parallel()
	f, chat := newAssistantFixture(t)
	memory := filepath.Join(".theora", "assistant", "memory", "MEMORY.md")
	f.write(memory, "- 기억: facts.md")
	f.write("outside.txt", "TOOL-OUTPUT-PRIVATE")
	first := queueAssistant(t, f, chat, "첫 사용자")
	requests := make(chan codex.Request, 4)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requests <- req
		if n == 0 {
			return response(
				toolCall("write_file", map[string]any{"path": filepath.Join(f.dir, ".theora", "assistant", "memory", "facts.md"), "content": "saved memory"}),
				toolCall("read_file", map[string]any{"path": filepath.Join(f.dir, "outside.txt")})), nil
		}
		if req.Observer == nil {
			t.Error("assistant lacks stream observer")
		} else {
			for _, ev := range []codex.StreamEvent{
				{Op: "begin", Target: codex.TargetAccount{Provider: "codex", Model: "designer"}},
				{Op: "append", Kind: "arguments", Name: "reply", Text: `{"text":"첫 답"}`},
			} {
				if err := req.Observer(ev); err != nil {
					return codex.Response{}, err
				}
			}
		}
		return response(toolCall("reply", map[string]any{"text": "첫 답"})), nil
	})
	f.tick()
	finishDesigner(t, f)
	one, two := <-requests, <-requests
	requireText(t, one.Instructions, "personal PC assistant", "All paths must be absolute PC paths")
	requireText(t, one.Items[0].Text, "# Conversation", "# Memory", "기억: facts.md", "# Turn", "첫 사용자")
	requireText(t, briefJSON(two.Items), "TOOL-OUTPUT-PRIVATE")
	if row := readDesignTurn(t, f, first); row.Answer != "첫 답" {
		t.Fatal(row)
	}
	checkAssistantStream(t, f)
	checkAssistantUndo(t, f, first.ID)
	second := queueAssistant(t, f, chat, "두 번째 사용자")
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return response(toolCall("reply", map[string]any{"text": "두 번째 답"})), nil
	})
	f.tick()
	finishDesigner(t, f)
	next := <-requests
	requireText(t, next.Items[0].Text, "첫 사용자", "첫 답", "두 번째 사용자")
	if len(next.Items) != 1 || strings.Contains(briefJSON(next.Items), "TOOL-OUTPUT-PRIVATE") || strings.Contains(briefJSON(next.Items), `"function_call"`) {
		t.Fatal("prior tools leaked", next.Items)
	}
	if row := readDesignTurn(t, f, second); row.Answer != "두 번째 답" || row.DraftAction != nil || len(row.Decision) != 0 {
		t.Fatal(row)
	}

}

func TestAssistantTurnNoRerun(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"open restart", "closed interrupted", "provider failure"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f, chat := newAssistantFixture(t)
			turn := queueAssistant(t, f, chat, "one request")
			var runID int64
			if mode == "open restart" {
				runID = openAssistantRun(t, f, turn)
			} else {
				entered := make(chan struct{})
				f.provider.set("/designer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
					close(entered)
					if mode == "provider failure" {
						return codex.Response{}, codex.ErrProviderUnavailable
					}
					<-ctx.Done()
					return codex.Response{}, ctx.Err()
				})
				f.tick()
				awaitSignal(t, entered)
				runID = f.e.designers[chat].runID
				if mode == "closed interrupted" {
					f.e.designers[chat].cancel()
				}
				finishDesigner(t, f)
				row := readDesignTurn(t, f, turn)
				if row.Error != "" || row.RunID != runID {
					t.Fatal("expected unfinished linked turn", row)
				}
				if mode == "provider failure" {
					f.clock.advance(time.Hour)
				}
			}
			count := f.provider.requestCount()
			f.tick()
			row := readDesignTurn(t, f, turn)
			runs, err := f.db.Runs(f.ctx, designRef(), nil)
			if err != nil || len(runs) != 1 || row.RunID != runID || row.Error != assistantInterrupted || row.Answer != "" {
				t.Fatal(row, runs, err)
			}
			if len(f.e.designers) != 0 || f.provider.requestCount() != count {
				t.Fatal("assistant request ran twice")
			}
			f.tick()
			if f.provider.requestCount() != count {
				t.Fatal("failed assistant turn retried")
			}
		})
	}
}

func TestAssistantMessageLimits(t *testing.T) {
	t.Parallel()
	turns := []store.DesignTurn{
		{ID: 1, Text: strings.Repeat("오", 25000), Answer: "old"},
		{ID: 2, Text: strings.Repeat("새", 20000), Answer: "new"},
		{ID: 3, Text: "pending"},
		{ID: 4, Text: "failed", Error: "failure line"},
	}
	text := assistantConversation(turns, 5)
	if utf8.RuneCountInString(text) > 40000 || strings.Contains(text, "old") || strings.Contains(text, "pending") {
		t.Fatal("conversation limit or pending", len(text))
	}
	requireText(t, text, "앞 대화 1턴 생략, 메모리를 본다", "new", "오류: failure line")
	f, chat := newAssistantFixture(t)
	f.write(".theora/assistant/memory/MEMORY.md", strings.Repeat("기", 9000))
	d, err := f.db.AcceptDesignTurn(f.ctx, chat, store.DesignTurnInput{Text: "attachment", Attachments: []store.DesignAttachment{{Name: "note.txt", Mime: "text/plain", Data: []byte("attachment text")}}}, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	spec := agent.Spec{ContextTokens: 166667, Assistant: &agent.Assistant{Policy: agent.AssistantPolicy{Mode: "sandbox"}, MemoryDir: filepath.Join(f.dir, ".theora", "assistant", "memory")}}
	packet, _, err := f.e.assistantMessage(f.ctx, d.DesignTurn, spec)
	if err != nil {
		t.Fatal(err)
	}
	memory := strings.Split(strings.Split(packet, "# Memory\n")[1], "\n# Turn")[0]
	if utf8.RuneCountInString(memory) != 8000 {
		t.Fatal("memory cap", utf8.RuneCountInString(memory))
	}
	requireText(t, packet, "# Attachments", "attachment text")

}

func checkAssistantStream(t *testing.T, f *fixture) {
	run, err := f.db.LastRun(f.ctx, designRef(), "design")
	if err != nil || run.Worktree != "" || run.Stage != "design" || run.Status != "succeeded" {
		t.Fatal(run, err)
	}
	if len(f.calls("AddWorktree")) != 0 {
		t.Fatal("assistant created a worktree")
	}
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	streamed := false
	for _, event := range events {
		if event.Kind == agent.Note && strings.Contains(event.Payload, `"design_stream"`) && strings.Contains(event.Payload, "첫 답") {
			streamed = true
		}
	}
	if !streamed {
		t.Fatal("no assistant answer stream note", events)
	}
}

func TestAssistantDisabled(t *testing.T) {
	t.Parallel()
	f, chat := newAssistantFixture(t)
	f.write(".theora/config/theora.json", `{}`)
	disabled := queueAssistant(t, f, chat, "꺼진 뒤")
	before := f.provider.requestCount()
	f.tick()
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, disabled); row.Error != assistantDisabled {
		t.Fatal(row)
	}
	if f.provider.requestCount() != before {
		t.Fatal("disabled assistant called provider")
	}
}

func openAssistantRun(t *testing.T, f *fixture, turn store.DesignTurn) int64 {
	runID, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetDesignTurnRun(f.ctx, turn.ID, runID); err != nil {
		t.Fatal(err)
	}
	reopenDesignQueue(t, f)

	return runID
}

func checkAssistantUndo(t *testing.T, f *fixture, turn int64) {
	path := filepath.Join(f.dir, ".theora", "assistant", "memory", "facts.md")
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "saved memory" {
		t.Fatal(string(data), err)
	}
	skipped, err := RestoreAssistantTurn(f.dir, turn)
	if err != nil || len(skipped) != 0 {
		t.Fatal(skipped, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("engine undo did not remove new file", err)
	}
}

func TestAssistantUndoPruning(t *testing.T) {
	t.Parallel()
	f, _ := newAssistantFixture(t)
	old, recent := assistantUndo(f.dir, 99), assistantUndo(f.dir, 100)
	for _, dir := range []string{old, recent} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	at := f.clock.Now().Add(-31 * 24 * time.Hour)
	if err := os.Chtimes(old, at, at); err != nil {
		t.Fatal(err)
	}
	at = f.clock.Now().Add(-29 * 24 * time.Hour)
	if err := os.Chtimes(recent, at, at); err != nil {
		t.Fatal(err)
	}
	if err := f.e.pruneAssistantUndo(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("old undo kept", err)
	}
	if _, err := os.Stat(recent); err != nil {
		t.Fatal("recent undo removed", err)
	}
}
