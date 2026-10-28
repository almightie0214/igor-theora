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
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	t.Run("SaveDraftWidth", caseDesignDraftWidth)
	for _, mode := range []string{"absent", "invalid", "empty fields", "selected", "rejected", "incomplete"} {
		t.Run(mode, func(t *testing.T) {

			f := newDesignFixture(t, nil)
			model := `{"provider":"claude","model":"selected","effort":"high","context_tokens":234567}`
			if value, ok := (map[string]string{"absent": "", "invalid": "{", "empty fields": "{}"})[mode]; ok {
				model = value
			}
			chat, id, err := f.db.AddDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "question", Model: model}, f.clock.Now())
			designOK(t, err)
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

func caseDesignDraftWidth(t *testing.T) {
	for _, tc := range []struct {
		name, result string
	}{
		{"single", "saved revision 1: sample tasks 1 edges 0\nwidth: tasks 1 chain 1 start 1 review-deps 0"},
		{"registered", "saved revision 1: sample tasks 1 edges 0\nwidth: tasks 1 chain 1 start 1 review-deps 0\nwarning: Goal sample is already registered; registering this draft updates it (omitted Tasks and deps stay; a nonempty deps list replaces that Task's deps)"},
		{"chain", "saved revision 1: sample tasks 3 edges 2\nwarning: width: tasks 3 chain 3 start 1 review-deps 0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDesignFixture(t, nil)
			turn := queueDesign(t, f, 0, "save sample")
			goal := draftGoal("sample")
			if tc.name == "registered" {
				g, tasks, edges, err := graph.ParseGoalSpec([]byte(briefJSON(goal)))
				designOK(t, err)
				designOK(t, f.db.AddGoal(f.ctx, g, tasks, edges))
			}
			if tc.name == "chain" {
				tasks := goal["tasks"].([]any)
				for _, link := range []struct{ id, dep string }{{"second", "build"}, {"third", "second"}} {
					tasks = append(tasks, map[string]any{"id": link.id, "title": link.id, "spec": "consume prerequisite", "deps": []string{link.dep}, "touches": []string{link.id + ".go"}})
				}
				goal["tasks"] = tasks
			}
			f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					return response(toolCall("save_draft", map[string]any{"design": "sample design", "goal": goal})), nil
				}
				var outputs []string
				for _, item := range req.Items {
					if item.Kind == "function_call_output" {
						outputs = append(outputs, item.Output)
					}
				}
				if output := strings.Join(outputs, "\n"); output != tc.result {
					t.Errorf("save_draft output = %q, want %q", output, tc.result)
				}
				return response(toolCall("reply", map[string]any{"text": "saved"})), nil
			})
			designOK(t, f.e.startDesigner(f.ctx))
			finishDesigner(t, f)
			if row := readDesignTurn(t, f, turn); row.Answer != "saved" || row.Error != "" {
				t.Fatal(row)
			}
			drafts, err := f.db.DesignDrafts(f.ctx, turn.ChatID)
			designOK(t, err)
			if len(drafts) != 1 || drafts[0].Revision != 1 {
				t.Fatal(drafts)
			}
		})
	}
}

func newDesignFixture(t *testing.T, tasks []graph.Task) *fixture {
	f := newFixture(t, tasks, nil)
	f.write(".theora/config/theora.json", `{}`)
	f.writeSettings(`{"roles":{"reviewer":{"provider":"codex","model":"reviewer","effort":"high"}}}`)
	f.write(".theora/roles/designer/agent.md", strings.Repeat("Discuss designs and save drafts before replying. ", 100))
	f.e = New(f.deps)
	return f
}

func queueDesign(t *testing.T, f *fixture, chat int64, text string) store.DesignTurn {
	_, id, err := f.db.AddDesignTurn(f.ctx, chat, store.DesignTurnInput{Text: text, Model: `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`}, f.clock.Now())
	designOK(t, err)
	rows, err := f.db.DesignChats(f.ctx)
	designOK(t, err)
	for _, c := range rows {
		_, turns, err := f.db.DesignChat(f.ctx, c.ID)
		designOK(t, err)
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
	designOK(t, err)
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
	designOK(t, err)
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

func caseChatDraftCollision(t *testing.T) {
	for _, name := range []string{"same-chat", "other-chat", "registered", "reserved"} {
		t.Run(name, func(t *testing.T) {

			f := newDesignFixture(t, nil)
			other := name == "other-chat"
			id := "sample"
			if name == "reserved" {
				id = "theora-compare-sample"
			}
			if name == "registered" || name == "reserved" {
				goal, tasks, edges, err := graph.ParseGoalSpec([]byte(briefJSON(draftGoal(id))))
				designOK(t, err)
				designOK(t, f.db.AddGoal(f.ctx, goal, tasks, edges))
			}
			turn := queueDesign(t, f, 0, "save sample")
			chat := turn.ChatID
			if other {
				var err error
				chat, err = f.db.AddDesignChat(f.ctx, "sandbox", nil, f.clock.Now())
				designOK(t, err)
			}
			_, err := f.db.SaveDesignDraft(f.ctx, chat, []byte(briefJSON(draftGoal(id))), f.clock.Now())
			designOK(t, err)
			f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					return response(toolCall("save_draft", map[string]any{"design": "sample design", "goal": draftGoal(id)})), nil
				}
				output := ""
				for _, item := range req.Items {
					if item.Kind == "function_call_output" {
						output += item.Output
					}
				}
				if !strings.Contains(output, "saved revision") || strings.Contains(output, "warning: draft sample exists in chat") != other {
					t.Errorf("collision warning for %s: %s", name, output)
				}
				if strings.Contains(output, "registering this draft updates it") != (name == "registered") || strings.Contains(output, "cannot be updated by a draft") != (name == "reserved") {
					t.Errorf("registration warning for %s: %s", name, output)
				}
				return response(toolCall("reply", map[string]any{"text": "saved"})), nil
			})
			designOK(t, f.e.startDesigner(f.ctx))
			finishDesigner(t, f)
			if row := readDesignTurn(t, f, turn); row.Answer != "saved" || row.Error != "" {
				t.Fatal(row)
			}
			drafts, err := f.db.DesignDrafts(f.ctx, turn.ChatID)
			designOK(t, err)
			want := int64(2)
			if other {
				want = 1
			}
			if len(drafts) != 1 || drafts[0].Revision != want {
				t.Fatal(drafts)
			}
		})
	}
}
