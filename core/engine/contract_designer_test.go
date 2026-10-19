package engine

import (
	"context"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
	"testing"
)

func TestDesignInputSnapshot(t *testing.T) {
	for _, mode := range []string{"absent", "invalid", "empty fields", "selected", "rejected", "incomplete"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			model := `{"provider":"claude","model":"selected","effort":"high","context_tokens":234567}`
			if value, ok := (map[string]string{"absent": "", "invalid": "{", "empty fields": "{}"})[mode]; ok {
				model = value
			}
			chat, id, err := f.db.AddDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "question", Model: model}, f.clock.Now())
			if err != nil {
				t.Fatal(err)
			}
			f.provider.set("/selected", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				if req.Provider != "claude" || req.Effort != "high" || len(req.Fallback) != 0 {
					t.Errorf("not the input snapshot: %+v", req)
				}
				if mode == "rejected" {
					return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "login"}
				}
				if mode == "incomplete" {
					return codex.Response{Status: "incomplete"}, nil
				}
				return response(toolCall("reply", map[string]any{"text": "selected answer"})), nil
			})
			f.tick()
			finishDesigner(t, f)
			turn := readDesignTurn(t, f, store.DesignTurn{ChatID: chat, ID: id})
			switch mode {
			case "selected":
				if turn.Answer != "selected answer" || turn.Error != "" || f.provider.count("/selected") != 1 {
					t.Fatal(turn)
				}
			case "rejected", "incomplete":
				if turn.Answer != "" || !f.e.authPaused || f.e.authProvider != "claude" || f.e.authRole().Model != "selected" {
					t.Fatal(turn, f.e.authProvider, f.e.authRole())
				}
			default:
				if turn.Error == "" || turn.Answer != "" || f.provider.requestCount() != 0 {
					t.Fatal("missing or invalid snapshot reached provider", turn)
				}
			}
		})
	}
}

func newDesignFixture(t *testing.T, tasks []graph.Task) *fixture {
	f := newBriefFixture(t, tasks)
	f.write(".theora/config/theora.json", `{"roles":{"reviewer":{"provider":"codex","model":"reviewer","effort":"high","context_tokens":166667}}}`)
	f.write(".theora/roles/designer/agent.md", strings.Repeat("Discuss designs and save drafts before replying. ", 100))
	f.e = New(f.deps)
	return f
}

func queueDesign(t *testing.T, f *fixture, chat int64, text string) store.DesignTurn {
	_, id, err := f.db.AddDesignTurn(f.ctx, chat, store.DesignTurnInput{Text: text, Model: `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`}, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	rows, err := f.db.DesignChats(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range rows {
		_, turns, err := f.db.DesignChat(f.ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, turn := range turns {
			if turn.ID == id {
				return turn
			}
		}
	}
	t.Fatal("turn missing")
	return store.DesignTurn{}
}

func finishDesigner(t *testing.T, f *fixture) {
	if len(f.e.designers) != 1 {
		t.Fatal("expected one design job", len(f.e.designers))
	}
	for chat := range f.e.designers {
		finishDesignerChat(t, f, chat)
	}
}

func finishDesignerChat(t *testing.T, f *fixture, chat int64) {
	slot := f.e.designers[chat]
	if slot == nil {
		t.Fatal("design job missing", chat)
	}
	err := waitDesigner(t, f, slot)

	slot.done <- err
	err = collectBackground(&slot)
	delete(f.e.designers, chat)
	if err != nil {
		t.Fatal(err)
	}
}

func waitDesigner(t *testing.T, f *fixture, slot *backgroundJob) error {
	select {
	case err := <-slot.done:
		return err
	case <-f.waitCtx.Done():
		t.Fatalf("designer join: %s", f.log.String())
		return nil
	}
}

func readDesignTurn(t *testing.T, f *fixture, turn store.DesignTurn) store.DesignTurn {
	_, turns, err := f.db.DesignChat(f.ctx, turn.ChatID)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range turns {
		if row.ID == turn.ID {
			return row
		}
	}
	t.Fatal("turn missing")
	return store.DesignTurn{}
}

func draftGoal(id string, deps ...string) map[string]any {
	if deps == nil {
		deps = []string{}
	}
	return map[string]any{"id": id, "title": "새 설계", "spec": "작업 목표", "tasks": []any{map[string]any{"id": "build", "title": "구현", "spec": "구현한다", "deps": deps, "touches": []string{"core/engine/designer.go"}, "allowed": []string{"core/engine/"}}}}
}
