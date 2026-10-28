package engine

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkTaskContextResetChain(t *testing.T, mode string) {
	f, chat, parent := newTaskContext(t)
	seq := addTaskContextQuestion(t, f, chat, parent)
	designOK(t, f.db.ResetDesignChat(f.ctx, chat, f.clock.Now()))
	path := filepath.Join(f.dir, ".theora", "assistant", "memory", "context.txt")
	f.write(".theora/assistant/memory/context.txt", "RECORDED-CONTEXT-RESULT")
	turn := queueDesign(t, f, chat, "read the saved context")
	requests := make(chan codex.Request, 2)
	step := 0
	f.provider.set("/designer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		step++
		requests <- req
		if step == 1 {
			return response(toolCall("read_file", map[string]any{"path": path})), nil
		}
		if mode != "continue" {
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		return designAnswer(req, "normal answer without question text"), nil
	})
	f.tick()
	assertTaskContextMaterial(t, requestText(awaitSignal(t, f.waitCtx, requests)), seq)
	assertTaskContextRead(t, awaitSignal(t, f.waitCtx, requests), true)
	if mode == "continue" {
		finishDesigner(t, f)
		prior := readDesignTurn(t, f, turn).RunID
		turn = queueDesign(t, f, chat, "continue with the saved result")
		req := finishTaskContextInput(t, f, turn)
		assertTaskContextRead(t, req, true)
		requireText(t, req.Items[len(req.Items)-1].Text, "# Turn\n")
		if designChainAt(t, f, turn).Prior != prior {
			t.Fatal("reset reinjection made its new chain invalid")
		}
		return
	}
	f.e.designers[chat].cancel()
	finishDesigner(t, f)
	reopenDesignQueue(t, f)
	if mode == "reset again" {
		// No clock advance: repeated resets must differ even at the same timestamp.
		designOK(t, f.db.ResetDesignChat(f.ctx, chat, f.clock.Now()))
	}
	req := finishTaskContextInput(t, f, turn)
	assertTaskContextMaterial(t, requestText(req), seq)
	assertTaskContextRead(t, req, mode == "restart")
	if mode == "restart" {
		requireText(t, req.Items[len(req.Items)-1].Text, "# Restart\n")
	} else if len(req.Items) != 1 || !strings.HasPrefix(req.Items[0].Text, "# Chat\n") {
		t.Fatal("a second reset retained the earlier raw chain", req.Items)
	}
}

func finishTaskContextInput(t *testing.T, f *fixture, turn store.DesignTurn) codex.Request {
	requests := make(chan codex.Request, 1)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return designAnswer(req, "finished context"), nil
	})
	f.tick()
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, turn); row.Answer != "finished context" || row.Error != "" {
		t.Fatal("context input did not finish", row, f.log.String())
	}
	return awaitSignal(t, f.waitCtx, requests)
}

func assertTaskContextRead(t *testing.T, req codex.Request, want bool) {
	found := false
	for _, item := range req.Items {
		if item.Kind == "function_call_output" && item.CallID == "read_file" && strings.Contains(item.Output, "RECORDED-CONTEXT-RESULT") {
			found = true
		}
	}
	if found != want {
		t.Fatal("recorded read result does not match the active context", found, want)
	}
}
