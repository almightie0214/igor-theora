package engine

import (
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
	"testing"
)

func newDesignFixture(t *testing.T, tasks []graph.Task) *fixture {
	f := newBriefFixture(t, tasks)
	f.write(".theora/config/theora.json", `{"roles":{"reviewer":{"provider":"codex","model":"reviewer","effort":"high","context_tokens":166667}}}`)
	f.write(".theora/roles/designer/agent.md", strings.Repeat("Discuss designs and save drafts before replying. ", 100))
	f.deps.Roles.Designer = Role{Provider: "codex", Model: "designer", ContextTokens: 166667}
	f.e = New(f.deps)
	return f
}

func queueDesign(t *testing.T, f *fixture, chat int64, text string) store.DesignTurn {
	_, id, err := f.db.AddDesignTurn(f.ctx, chat, store.DesignTurnInput{Text: text}, f.clock.Now())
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
