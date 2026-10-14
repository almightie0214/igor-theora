package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestDesignContextModel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, provider, model, roles string
		window                       int64
	}{
		{"spec", "codex", "designer", `{"reviewer":{"provider":"codex","model":"designer","context_tokens":100000}}`, 166667},
		{"explicit minimum", "xai", "other", `{"designer":[{"provider":"codex","model":"designer","effort":"high","context_tokens":166667},{"provider":"xai","model":"other","effort":"high","context_tokens":400000}],"reviewer":{"provider":"xai","model":"other","context_tokens":200000}}`, 200000},
		{"provider differs", "claude", "designer", `{"reviewer":{"provider":"codex","model":"designer","context_tokens":200000}}`, 0},
		{"built in", "claude", "claude-opus-test", `{}`, 1000000},
		{"explicit before table", "xai", "grok-4.7", `{"curator":{"provider":"xai","model":"grok-4.7","context_tokens":200000}}`, 200000},
		{"unknown", "xai", "unknown", `{}`, 0},
		{"invalid settings", "xai", "unknown", `null`, 0},
		{"without config", "xai", "unknown", "", 0},
		{"no provider", "", "designer", `{}`, 0},
		{"no model", "codex", "", `{}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			if tc.roles != "" {
				f.write(".theora/config/theora.json", `{"roles":`+tc.roles+`}`)
			}
			turn := queueDesign(t, f, 0, "컨텍스트 모델")
			f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if req.Provider != "codex" || req.Model != "designer" {
					t.Error("unexpected request target", req.Provider, req.Model)
				}
				r := response(toolCall("list_dir", map[string]any{"path": "."}))
				if n > 0 {
					r = response(toolCall("reply", map[string]any{"text": "답"}))
				}
				r.Provider, r.Model, r.Usage.Input, r.Usage.CachedInput = tc.provider, tc.model, 31+n, 20
				return r, nil
			})
			f.tick()
			finishDesigner(t, f)
			row := readDesignTurn(t, f, turn)
			model, used := tc.provider+"/"+tc.model, int64(32)
			if tc.provider == "" || tc.model == "" {
				model, used = "", 0
			}
			if row.AnsweredModel != model || row.ContextUsed != used || row.ContextWindow != tc.window {
				t.Fatalf("model=%q used=%d window=%d; want %q/%d/%d; logs=%s", row.AnsweredModel, row.ContextUsed, row.ContextWindow, model, used, tc.window, f.log.String())
			}
		})
	}
	t.Run("last main response not delta event", testDesignContextLast)
	t.Run("stopped last response", testDesignContextStop)
}

func testDesignContextLast(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "본 응답")
	f.provider.set("/designer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			r := response(toolCall("list_dir", map[string]any{"path": "."}))
			r.Provider, r.Model, r.Usage.Input = "codex", "designer", 123
			return r, nil
		}
		// Script the compaction event pair, followed by an unsuccessful main
		// request. The latest model_response is deliberately not Result.Last.
		for _, event := range []struct {
			kind  string
			value any
		}{
			{agent.ModelRequest, codex.Request{Instructions: agent.CheckpointInstructions}},
			{agent.ModelResponse, codex.Response{Provider: "xai", Model: "delta", Usage: codex.Usage{Input: 999}}},
		} {
			data, err := json.Marshal(event.value)
			if err == nil {
				row := readDesignTurn(t, f, turn)
				err = f.db.AppendEvent(ctx, row.RunID, event.kind, string(data), f.clock.Now())
			}
			if err != nil {
				return codex.Response{}, err
			}
		}
		return codex.Response{}, codex.ErrContextOverflow
	})
	f.tick()
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	if row.Error != designBudgetLine || row.AnsweredModel != "codex/designer" || row.ContextUsed != 123 || row.ContextWindow != 166667 {
		t.Fatal(row)
	}
	events, err := f.db.Events(f.ctx, row.RunID)
	if err != nil {
		t.Fatal(err)
	}
	var last codex.Response
	for _, event := range events {
		if event.Kind == agent.ModelResponse {
			if err := json.Unmarshal([]byte(event.Payload), &last); err != nil {
				t.Fatal(err)
			}
		}
	}
	if last.Model != "delta" {
		t.Fatal("delta must be latest model_response", last)
	}
}

func testDesignContextStop(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	f.write(".theora/config/theora.json", `{"roles":{"reviewer":{"provider":"xai","model":"other","context_tokens":200000}}}`)
	turn := queueDesign(t, f, 0, "정지 측정")
	entered := make(chan struct{}, 1)
	f.provider.set("/designer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			entered <- struct{}{}
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		r := response(toolCall("list_dir", map[string]any{"path": "."}))
		r.Provider, r.Model, r.Usage.Input = "xai", "other", 0
		return r, nil
	})
	f.tick()
	awaitSignal(t, entered)
	stopDesign(t, f, turn)
	if err := f.e.stopDesigner(f.ctx); err != nil {
		t.Fatal(err)
	}
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	checkStoppedDesign(t, f, turn, row.RunID)
	if row.AnsweredModel != "xai/other" || row.ContextUsed != 0 || row.ContextWindow != 200000 {
		t.Fatal(fmt.Sprintf("stopped measurement: %+v", row))
	}
	if err := f.db.FinishStoppedDesignTurn(f.ctx, turn.ID, row.RunID, store.DesignTurnMeta{}); err != nil {
		t.Fatal(err)
	}
	if next := readDesignTurn(t, f, turn); next.AnsweredModel != row.AnsweredModel || next.ContextWindow != row.ContextWindow {
		t.Fatal(next)
	}
}
