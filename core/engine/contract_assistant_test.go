package engine

import (
	"context"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func caseAssistantTurn(t *testing.T) {
	t.Parallel()
	f, chat := newAssistantFixture(t)
	memory := filepath.Join(".theora", "assistant", "memory", "MEMORY.md")
	f.write(memory, "- 기억: facts.md")
	f.write("outside.txt", "TOOL-OUTPUT-PRIVATE")
	steered := queueAssistant(t, f, chat, "끼어든 사용자")
	designOK(t, f.e.publishDesignTurn(f.ctx, steered, 0, designSteeredResult(), store.DesignTurnMeta{}))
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
	one, two := awaitSignal(t, f.waitCtx, requests), awaitSignal(t, f.waitCtx, requests)
	requireText(t, one.Instructions, "personal PC assistant", "All paths must be absolute PC paths")
	requireText(t, one.Items[0].Text, "# Conversation", "# Memory", "기억: facts.md", "# Turn\n이름: 비서\n", "첫 사용자", "끼어든 사용자")
	requireText(t, briefJSON(two.Items), "TOOL-OUTPUT-PRIVATE")
	if row := readDesignTurn(t, f, first); row.Answer != "첫 답" || strings.Contains(one.Items[0].Text, store.DesignSteeredText) {
		t.Fatal(row)
	}
	checkAssistantStream(t, f)
	checkAssistantUndo(t, f, first.ID)
	f.write(".theora/config/theora.json", `{"assistant":{"name":"나래","mode":"sandbox","folders":[],"rules":[],"detect_threshold":0.8}}`)
	second := queueAssistant(t, f, chat, "두 번째 사용자")
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return response(toolCall("reply", map[string]any{"text": "두 번째 답"})), nil
	})
	f.tick()
	finishDesigner(t, f)
	next := awaitSignal(t, f.waitCtx, requests)
	requireText(t, next.Items[0].Text, "# Turn\n이름: 나래\n", "첫 사용자", "첫 답", "두 번째 사용자")
	if len(next.Items) != 1 || strings.Contains(briefJSON(next.Items), "TOOL-OUTPUT-PRIVATE") || strings.Contains(briefJSON(next.Items), `"function_call"`) {
		t.Fatal("prior tools leaked", next.Items)
	}
	if row := readDesignTurn(t, f, second); row.Answer != "두 번째 답" || row.DraftAction != nil || len(row.Decision) != 0 {
		t.Fatal(row)
	}

}

func caseAssistantTurnNoRerun(t *testing.T) {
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
				awaitSignal(t, f.waitCtx, entered)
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

func checkAssistantStream(t *testing.T, f *fixture) {
	run, err := f.db.LastRun(f.ctx, designRef(), "design")
	if err != nil || run.Worktree != "" || run.Stage != "design" || run.Status != "succeeded" {
		t.Fatal(run, err)
	}
	if len(f.calls("AddWorktree")) != 0 {
		t.Fatal("assistant created a worktree")
	}
	events, err := f.db.Events(f.ctx, run.ID)
	designOK(t, err)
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

func openAssistantRun(t *testing.T, f *fixture, turn store.DesignTurn) int64 {
	runID, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	designOK(t, err)
	designOK(t, f.db.SetDesignTurnRun(f.ctx, turn.ID, runID))
	reopenDesignQueue(t, f)

	return runID
}

func checkAssistantUndo(t *testing.T, f *fixture, turn int64) {
	path := filepath.Join(f.dir, ".theora", "assistant", "memory", "facts.md")
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "saved memory" {
		t.Fatal(string(data), err)
	}
	if skipped, err := RestoreAssistantTurn(f.dir, turn); err != nil || len(skipped) != 0 {
		t.Fatal(skipped, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("engine undo did not remove new file", err)
	}
}

func newAssistantFixture(t *testing.T) (*fixture, int64) {
	f := newDesignFixture(t, nil)
	for _, name := range []string{"agent.md", "tools.md"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "roles", "assistant", name))
		designOK(t, err)
		f.write(filepath.Join(".theora", "roles", "assistant", name), string(data))
	}
	f.write(".theora/config/theora.json", `{"assistant":{"mode":"sandbox","folders":[],"rules":[],"detect_threshold":0.8}}`)
	chat, err := f.db.AssistantChat(f.ctx, f.clock.Now())
	designOK(t, err)
	return f, chat
}

func queueAssistant(t *testing.T, f *fixture, chat int64, text string) store.DesignTurn {
	d, err := f.db.AcceptDesignTurn(f.ctx, chat, store.DesignTurnInput{Text: text, Model: `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`}, f.clock.Now())
	designOK(t, err)
	return d.DesignTurn
}
