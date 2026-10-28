package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkTaskContextResetCompact(t *testing.T, mode string) {
	f, chat, parent := newTaskContext(t)
	seq := addTaskContextQuestion(t, f, chat, parent)
	designOK(t, f.db.ResetDesignChat(f.ctx, chat, f.clock.Now()))
	if mode != "reset during summary" {
		taskContextLongAnswers(t, f, chat, seq)
	}
	if mode == "automatic" {
		f.write(".theora/roles/designer/agent.md", strings.Repeat("Use these changed role instructions for this request. ", 160))
	}
	executionSQL(t, f, `UPDATE design_chats SET model=? WHERE id=?`, taskContextModel, chat)
	summaries := make(chan codex.Request, 1)
	f.provider.set("/designer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		if !agent.CheckpointRequest(req) {
			return designAnswer(req, "after automatic summary"), nil
		}
		summaries <- req
		if mode == "reset during summary" {
			designOK(t, f.db.ResetDesignChat(ctx, chat, f.clock.Now()))
			return chatDeltaResponse(`{"notes":["folded question"]}`), nil
		}
		data, err := json.Marshal(map[string][]string{"notes": {taskContextBody}})
		return chatDeltaResponse(string(data)), err
	})
	var compact store.DesignTurn
	if mode == "automatic" {
		compact = queueDesign(t, f, chat, "trigger automatic summary after reset")
	} else {
		id, err := f.db.RequestDesignCompact(f.ctx, chat, f.clock.Now())
		designOK(t, err)
		compact = store.DesignTurn{ID: id, ChatID: chat}
	}
	f.tick()
	finishDesigner(t, f)
	select {
	case req := <-summaries:
		assertTaskContextMaterial(t, requestText(req), seq)
	default:
		t.Fatal("reset reinjection was absent from the compression input")
	}
	c, turns, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	if mode == "reset during summary" {
		if c.Checkpoint != "" || c.CheckpointTainted || !turns[0].CompactedAt.IsZero() {
			t.Fatal("late summary superseded a newer reset", c, turns[0])
		}
		if row := readDesignTurn(t, f, compact); row.Answer != "압축하지 못했습니다." {
			t.Fatal("stale summary was published", row)
		}
	} else if !c.CheckpointTainted || turns[0].CompactedAt.IsZero() || !strings.Contains(c.Checkpoint, "QUESTION-RAW") {
		t.Fatal("compression lost the active Task question", c, turns[0])
	}
	next := queueDesign(t, f, chat, "continue after compression")
	req := finishTaskContextInput(t, f, next)
	requireText(t, requestText(req), taskContextBody)
	if mode == "reset during summary" {
		assertTaskContextMaterial(t, requestText(req), seq)
	} else {
		kind := "checkpoint"
		if mode == "automatic" {
			kind = "continued"
		}
		assertTaskContextTaint(t, f, readDesignTurn(t, f, next), kind)
	}
}

func taskContextLongAnswers(t *testing.T, f *fixture, chat, seq int64) {
	for i := 0; i < 2; i++ {
		turn := queueDesign(t, f, chat, "answer without quoting the Task question")
		f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			assertTaskContextMaterial(t, requestText(req), seq)
			return designAnswer(req, strings.Repeat("normal answer ", 1700)), nil
		})
		f.tick()
		finishDesigner(t, f)
		if row := readDesignTurn(t, f, turn); strings.Contains(row.Answer, taskContextBody) || row.Error != "" {
			t.Fatal("normal answer must not supply the omitted question", row.Error)
		}
	}
}
