package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"sort"
	"strings"
	"testing"
	"testing/synctest"
)

func TestDesignInputSnapshot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	t.Run("SaveDraftSchema", fixtureBubble(caseDesignDraftSchema))
	t.Run("SaveDraftWidth", caseDesignDraftWidth)
	t.Run("SaveDraftEdits", caseDesignDraftEdits)
	t.Run("RelatedGoals", caseDesignRelatedGoals)
	t.Run("RelatedGoalsErrors", caseDesignRelatedErrors)
	for _, mode := range []string{"absent", "invalid", "empty fields", "selected", "rejected", "failed", "incomplete"} {
		testBody := func(t *testing.T) {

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
				if mode == "failed" {
					return codex.Response{Status: "failed", Error: "refusal"}, nil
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
			case "failed", "incomplete":
				assertDesignInternalFailure(t, f, turn)
			case "rejected":
				if turn.Answer != "" || !f.e.authPaused || f.e.authProvider != "claude" || f.e.authRole().Model != "selected" {
					t.Fatal(turn, f.e.authProvider, f.e.authRole())
				}
			default:
				if turn.Error == "" || turn.Answer != "" || f.provider.requestCount() != 0 {
					t.Fatal("missing or invalid snapshot reached provider", turn)
				}
			}
		}
		t.Run(mode, func(t *testing.T) { synctest.Test(t, testBody) })
	}
}

func assertDesignInternalFailure(t *testing.T, f *fixture, turn store.DesignTurn) {
	runs, err := f.db.Runs(f.waitCtx, designRef(), nil)
	designOK(t, err)
	var current store.Run
	for _, run := range runs {
		if run.ID == turn.RunID {
			current = run
		}
	}
	if turn.Answer != "" || !strings.Contains(turn.Error, "internal_error") || current.Status != "failed" || current.Failure != graph.InternalError {
		t.Fatal("request failure was not terminal internal_error", turn, current)
	}
	if f.e.authPaused || f.e.backoff != 0 || !f.e.startAfter.IsZero() {
		t.Fatal("request failure blocked admission", f.e.authPaused, f.e.backoff, f.e.startAfter)
	}
}

func assertDesignProviderWait(t *testing.T, f *fixture, turn store.DesignTurn, auth bool) {
	runs, err := f.db.Runs(f.waitCtx, designRef(), nil)
	designOK(t, err)
	want := graph.ProviderUnavailable
	if auth {
		want = graph.ProviderRejected
	}
	if len(runs) != 1 || runs[0].ID != turn.RunID || runs[0].Status != "failed" || runs[0].Failure != want {
		t.Fatal("provider wait lost its failure scope", runs, want)
	}
	if f.e.authPaused != auth || (!auth && (f.e.backoff == 0 || f.e.startAfter.IsZero())) {
		t.Fatal("provider wait has wrong admission scope", f.e.authPaused, f.e.backoff, f.e.startAfter)
	}
}

type draftEditCase struct {
	name, scope, wantDesign, wantTitle, wantError string
	args                                          map[string]any
}

func caseDesignDraftEdits(t *testing.T) {
	changedGoal := draftGoal("sample")
	changedGoal["title"] = "새 카드"
	invalidGoal := draftGoal("sample")
	invalidGoal["tasks"].([]any)[0].(map[string]any)["touches"] = []string{}
	edit := func(old, next string) map[string]string { return map[string]string{"old": old, "new": next} }
	for _, tc := range []draftEditCase{
		{name: "edits only", args: map[string]any{"id": "D-1", "edits": []any{edit("alpha α", "new α")}}, wantDesign: "new α\nbeta β"},
		{name: "goal only", args: map[string]any{"id": "D-1", "goal": changedGoal}, wantTitle: "새 카드"},
		{name: "edits and goal", args: map[string]any{"id": "D-1", "edits": []any{edit("alpha α", "new α")}, "goal": changedGoal}, wantDesign: "new α\nbeta β", wantTitle: "새 카드"},
		{name: "sequential edits", args: map[string]any{"id": "D-1", "edits": []any{edit("alpha", "next"), edit("next α", "final α")}}, wantDesign: "final α\nbeta β"},
		{name: "delete text", args: map[string]any{"id": "D-1", "edits": []any{edit("alpha α\n", "")}}, wantDesign: "beta β"},
		{name: "design only", args: map[string]any{"id": "D-1", "design": "replacement"}, wantDesign: "replacement"},
		{name: "empty design", args: map[string]any{"id": "D-1", "design": ""}},
		{name: "id only", args: map[string]any{"id": "D-1"}},
		{name: "target among two", scope: "two", args: map[string]any{"id": "D-1", "edits": []any{edit("alpha", "target")}}, wantDesign: "target α\nbeta β"},
		{name: "missing old", args: map[string]any{"id": "D-1", "edits": []any{edit("absent", "next")}}, wantError: "edits[1].old"},
		{name: "repeated old", args: map[string]any{"id": "D-1", "edits": []any{edit("a", "next")}}, wantError: "found 3 matches"},
		{name: "atomic edits", args: map[string]any{"id": "D-1", "edits": []any{edit("alpha", "next"), edit("absent", "bad")}}, wantError: "edits[2].old"},
		{name: "invalid merged card", args: map[string]any{"id": "D-1", "edits": []any{edit("alpha", "next")}, "goal": invalidGoal}, wantError: "touches_required"},
		{name: "goal cannot contain design", args: map[string]any{"id": "D-1", "goal": map[string]any{"title": "sample", "design": "bad"}}, wantError: "goal must not contain design"},
		{name: "new edits", scope: "none", args: map[string]any{"id": "D-1", "edits": []any{edit("alpha", "next")}}, wantError: "stored draft"},
		{name: "new goal only", scope: "none", args: map[string]any{"id": "D-1", "goal": changedGoal}, wantError: "stored draft"},
		{name: "new design only", scope: "none", args: map[string]any{"id": "D-1", "design": "new"}, wantError: "stored draft"},
		{name: "other chat is not a base", scope: "other chat", args: map[string]any{"id": "D-1", "edits": []any{edit("alpha", "next")}}, wantError: "stored draft"},
		{name: "registered goal is not a base", scope: "registered", args: map[string]any{"id": "D-1", "edits": []any{edit("alpha", "next")}}, wantError: "stored draft"},
	} {
		t.Run(tc.name, fixtureBubble(func(t *testing.T) { checkDesignDraftEdit(t, tc) }))
	}
}

func checkDesignDraftEdit(t *testing.T, tc draftEditCase) {
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "edit draft")
	original := draftGoal("sample")
	original["design"] = "alpha α\nbeta β"
	seedDraftEditCase(t, f, turn, original, tc.scope)
	before, err := f.db.DesignDrafts(f.ctx, turn.ChatID)
	designOK(t, err)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("save_draft", tc.args)), nil
		}
		out := ""
		for _, item := range req.Items {
			if item.Kind == "function_call_output" {
				out = item.Output
			}
		}
		if tc.wantError != "" {
			if !strings.HasPrefix(out, "tool_error:") || !strings.Contains(out, tc.wantError) {
				t.Errorf("expected tool error %q, got %q", tc.wantError, out)
			}
		} else {
			wantLabel := "sample"
			if tc.wantTitle != "" {
				wantLabel = tc.wantTitle
			}
			if !strings.HasPrefix(out, "saved D-1 revision 2: "+wantLabel+" tasks 1 edges 0\nwidth: tasks 1 chain 1 start 1 review-deps 0") {
				t.Errorf("unexpected save result %q", out)
			}
		}
		return response(toolCall("reply", map[string]any{"text": "continued"})), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, turn); row.Answer != "continued" || row.Error != "" {
		t.Fatal("save result did not continue run", row)
	}
	after, err := f.db.DesignDrafts(f.ctx, turn.ChatID)
	designOK(t, err)
	if tc.wantError != "" {
		if briefJSON(after) != briefJSON(before) {
			t.Fatal("failed save changed stored drafts", before, after)
		}
		return
	}
	if len(after) != len(before) {
		t.Fatal("changed draft count", before, after)
	}
	for i, draft := range after {
		if draft.ID != "D-1" {
			if briefJSON(draft) != briefJSON(before[i]) {
				t.Fatal("changed another draft", draft)
			}
			continue
		}
		if tc.wantDesign != "" || tc.name == "empty design" {
			original["design"] = tc.wantDesign
		}
		if tc.wantTitle != "" {
			original["title"] = tc.wantTitle
		}
		var body map[string]any
		designOK(t, json.Unmarshal(draft.Body, &body))
		if draft.Revision != 2 || briefJSON(body) != briefJSON(original) {
			t.Fatal("merged draft differs from complete save", draft.Revision, string(draft.Body), briefJSON(original))
		}
	}
}

func seedDraftEditCase(t *testing.T, f *fixture, turn store.DesignTurn, card map[string]any, scope string) {
	switch scope {
	case "none":
		return
	case "registered":
		g, tasks, edges, err := graph.ParseGoalSpec([]byte(briefJSON(card)))
		designOK(t, err)
		designOK(t, f.db.AddGoal(f.ctx, g, tasks, edges))
	case "other chat":
		chat, err := f.db.AddDesignChat(f.ctx, "sandbox", nil, f.clock.Now())
		designOK(t, err)
		_, _, err = seedIdleDesignDraft(t, f, chat, "", []byte(briefJSON(card)))
		designOK(t, err)
	default:
		_, _, err := f.db.SaveDesignTurnDraft(f.ctx, turn.ChatID, turn.ID, "", []byte(briefJSON(card)), f.clock.Now())
		designOK(t, err)
		if scope == "two" {
			other := draftGoal("other")
			other["design"] = "alpha α\nbeta β"
			_, _, err := f.db.SaveDesignTurnDraft(f.ctx, turn.ChatID, turn.ID, "", []byte(briefJSON(other)), f.clock.Now())
			designOK(t, err)
		}
	}
}

func caseDesignDraftSchema(t *testing.T) {
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "save every declared card field")
	var card map[string]any
	var saved []store.DesignDraft
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			for _, tool := range req.Tools {
				if tool.Name != "save_draft" {
					continue
				}
				var schema struct{ Properties map[string]json.RawMessage }
				designOK(t, json.Unmarshal(tool.Parameters, &schema))
				card = designDeclaredValue(t, schema.Properties["goal"], "goal").(map[string]any)
				return response(toolCall("save_draft", map[string]any{"design": "schema design", "goal": card})), nil
			}
			return codex.Response{}, fmt.Errorf("save_draft declaration missing")
		case 1:
			output := req.Items[len(req.Items)-1].Output
			if !strings.HasPrefix(output, "saved D-1 revision 1: G-1 tasks 1 edges 1\n") {
				return codex.Response{}, fmt.Errorf("declared card rejected: %s", output)
			}
			var err error
			saved, err = f.db.DesignDrafts(f.ctx, turn.ChatID)
			designOK(t, err)
			var invalid map[string]any
			designOK(t, json.Unmarshal([]byte(briefJSON(card)), &invalid))
			invalid["tasks"].([]any)[0].(map[string]any)["brief"] = "why: reason; what: result; how: method"
			return response(toolCall("save_draft", map[string]any{"design": "must not be saved", "goal": invalid})), nil
		default:
			if output := req.Items[len(req.Items)-1].Output; !strings.HasPrefix(output, "tool_error: json_type at $.tasks[0].brief: expected object") {
				t.Errorf("string brief did not retain json_type rejection: %s", output)
			}
			return response(toolCall("reply", map[string]any{"text": "schema checked"})), nil
		}
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, turn); row.Answer != "schema checked" || row.Error != "" {
		t.Fatal(row)
	}
	after, err := f.db.DesignDrafts(f.ctx, turn.ChatID)
	designOK(t, err)
	if len(saved) != 1 || saved[0].Revision != 1 || briefJSON(after) != briefJSON(saved) {
		t.Fatal("rejected brief changed stored draft", saved, after)
	}
	card["design"] = "schema design"
	var stored map[string]any
	designOK(t, json.Unmarshal(after[0].Body, &stored))
	if briefJSON(stored) != briefJSON(card) {
		t.Fatal("declared card values were not preserved", string(after[0].Body), briefJSON(card))
	}
}

func designDeclaredValue(t *testing.T, raw json.RawMessage, at string) any {
	t.Helper()
	var schema struct {
		Type       string
		Properties map[string]json.RawMessage
		Items      json.RawMessage
	}
	designOK(t, json.Unmarshal(raw, &schema))
	switch schema.Type {
	case "object":
		value := make(map[string]any, len(schema.Properties))
		for name, property := range schema.Properties {
			value[name] = designDeclaredValue(t, property, at+"."+name)
		}
		return value
	case "array":
		return []any{designDeclaredValue(t, schema.Items, at+"[]")}
	case "string":
		values := map[string]string{
			"goal.id": "G-1", "goal.defect_of": "G-2/T-1", "goal.related_goals[]": "G-2",
			"goal.tasks[].id": "T-1", "goal.tasks[].deps[]": "G-2/T-1",
			"goal.tasks[].touches[]": "core/engine/designer.go", "goal.tasks[].allowed[]": "core/engine/",
			"goal.tasks[].checks[][]": "echo",
		}
		if value, ok := values[at]; ok {
			return value
		}
		return "value for " + at
	default:
		t.Errorf("unsupported declared kind %q at %s", schema.Type, at)
		return nil
	}
}

func caseDesignDraftWidth(t *testing.T) {
	for _, tc := range []struct {
		name, result string
	}{
		{"single", "saved D-1 revision 1: sample tasks 1 edges 0\nwidth: tasks 1 chain 1 start 1 review-deps 0"},
		{"registered", "saved D-1 revision 1: G-2 tasks 1 edges 0\nwidth: tasks 1 chain 1 start 1 review-deps 0\nwarning: Goal G-2 is already registered; registering this draft updates it (omitted Tasks and deps stay; a nonempty deps list replaces that Task's deps)"},
		{"chain", "saved D-1 revision 1: sample tasks 3 edges 2\nwarning: width: tasks 3 chain 3 start 1 review-deps 0"},
	} {
		testBody := func(t *testing.T) {
			f := newDesignFixture(t, nil)
			turn := queueDesign(t, f, 0, "save sample")
			goal := draftGoal("sample")
			if tc.name == "registered" {
				g, tasks, edges, err := graph.ParseGoalSpec([]byte(briefJSON(goal)))
				designOK(t, err)
				created, _, err := f.db.RegisterGoal(f.ctx, g, tasks, edges)
				designOK(t, err)
				goal = draftGoal(created.ID)
			}
			if tc.name == "chain" {
				tasks := goal["tasks"].([]any)
				for _, link := range []struct{ title, dep string }{{"second", "1"}, {"third", "2"}} {
					tasks = append(tasks, map[string]any{"title": link.title, "spec": "consume prerequisite", "deps": []string{link.dep}, "touches": []string{link.title + ".go"}})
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
		}
		t.Run(tc.name, func(t *testing.T) { synctest.Test(t, testBody) })
	}
}

func newDesignFixture(t *testing.T, tasks []graph.Task, readTables ...string) *fixture {
	f := newFixture(t, tasks, nil, readTables...)
	f.setGate([]string{"./fixture", "pass"})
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
	task := map[string]any{"title": "구현", "spec": "구현한다", "deps": deps, "touches": []string{"core/engine/designer.go"}, "allowed": []string{"core/engine/"}}
	card := map[string]any{"title": "새 설계", "spec": "작업 목표", "tasks": []any{task}}
	if _, ok := graph.ParseGoalID(id); ok {
		card["id"] = id
	} else if id != "" {
		card["title"] = id
	}
	return card
}

func caseChatDraftCollision(t *testing.T) {
	for _, name := range []string{"same-chat", "other-chat", "registered", "reserved"} {
		testBody := func(t *testing.T) {

			f := newDesignFixture(t, nil)
			other := name == "other-chat"
			id := "G-2"
			if name == "registered" || name == "reserved" {
				goal, tasks, edges, err := graph.ParseGoalSpec([]byte(briefJSON(draftGoal("sample"))))
				designOK(t, err)
				if name == "reserved" {
					goal.Compare = true
				}
				created, _, err := f.db.RegisterGoal(f.ctx, goal, tasks, edges)
				designOK(t, err)
				id = created.ID
			}
			turn := queueDesign(t, f, 0, "save sample")
			chat := turn.ChatID
			if other {
				var err error
				chat, err = f.db.AddDesignChat(f.ctx, "sandbox", nil, f.clock.Now())
				designOK(t, err)
			}
			if other {
				_, _, err := seedIdleDesignDraft(t, f, chat, "", []byte(briefJSON(draftGoal(id))))
				designOK(t, err)
			} else {
				_, _, err := f.db.SaveDesignTurnDraft(f.ctx, chat, turn.ID, "", []byte(briefJSON(draftGoal(id))), f.clock.Now())
				designOK(t, err)
			}
			f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					args := map[string]any{"design": "sample design", "goal": draftGoal(id)}
					if !other {
						args["id"] = "D-1"
					}
					return response(toolCall("save_draft", args)), nil
				}
				output := ""
				for _, item := range req.Items {
					if item.Kind == "function_call_output" {
						output += item.Output
					}
				}
				if !strings.Contains(output, "saved D-1 revision") || strings.Contains(output, "warning: draft "+id+" exists in chat") != other {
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
		}
		t.Run(name, func(t *testing.T) { synctest.Test(t, testBody) })
	}
}

type relatedFixture struct {
	done, closed, active, unrelated, candidate string
	doneSupply, closedSupply, closedConsume    string
	roles                                      map[string]string
}

func seedDesignRelated(t *testing.T, f *fixture) relatedFixture {
	rel := relatedFixture{roles: map[string]string{}}
	for _, role := range []string{"done-src", "closed-src", "active-src", "unrelated"} {
		goal := graph.Goal{Title: "title-" + role, Summary: "summary-" + role, Spec: "responsibility-" + role, Design: "PRIVATE-DESIGN-LOG-" + role}
		tasks := []graph.Task{
			{ID: "1", Title: "supply-" + role, Spec: "supply-contract-" + role, Status: graph.Pending, Touches: []string{"separate/" + role}},
			{ID: "2", Title: "consume-" + role, Spec: "consume-contract-" + role, Status: graph.Pending, Touches: []string{"separate/" + role}},
		}
		edges := []graph.Edge{{From: "1", To: "2"}}
		if role == "closed-src" {
			edges = append(edges, graph.Edge{FromGoal: rel.done, From: rel.doneSupply, To: "2"})
		}
		created, assigned, err := f.db.RegisterGoal(f.ctx, goal, tasks, edges)
		designOK(t, err)
		rel.roles[created.ID] = role
		switch role {
		case "done-src":
			rel.done, rel.doneSupply = created.ID, assigned[0].ID
		case "closed-src":
			rel.closed, rel.closedSupply, rel.closedConsume = created.ID, assigned[0].ID, assigned[1].ID
		case "active-src":
			rel.active = created.ID
		case "unrelated":
			rel.unrelated = created.ID
		}
	}
	executionSQL(t, f, "UPDATE tasks SET status='done',merged_commit='completed' WHERE goal_id=?", rel.done)
	executionSQL(t, f, "UPDATE tasks SET status='blocked',blocked_reason='closed: user choice' WHERE goal_id=?", rel.closed)
	for i := 0; i < 41; i++ {
		designOK(t, f.db.AddGoal(f.ctx, graph.Goal{Title: fmt.Sprintf("recent-%d", i), Spec: "recent"}, nil, nil))
	}
	card := draftGoal("sample")
	card["related_goals"] = []string{rel.done, rel.closed}
	g, tasks, edges, err := graph.ParseGoalSpec([]byte(briefJSON(card)))
	designOK(t, err)
	created, _, err := f.db.RegisterGoal(f.ctx, g, tasks, edges)
	designOK(t, err)
	rel.candidate = created.ID
	selectExecution(t, f, "project", "stop", "")
	return rel
}

func designWorkSnapshot(t *testing.T, f *fixture) string {
	goals, err := f.db.Goals(f.ctx)
	designOK(t, err)
	control, err := f.db.ExecutionControl(f.ctx)
	designOK(t, err)
	state := map[string]any{"goals": goals, "control": control}
	for _, goal := range goals {
		g, tasks, edges, err := f.db.GoalCard(f.ctx, goal.ID)
		designOK(t, err)
		sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
		state[goal.ID] = []any{g, tasks, edges}
		for _, task := range tasks {
			selection, err := f.db.TaskExecution(f.ctx, ref(task))
			designOK(t, err)
			state[goal.ID+"/"+task.ID] = selection
		}
	}
	return briefJSON(state)
}

func designRelatedSection(text, candidate string) string {
	_, section, _ := strings.Cut(text, "Candidate "+candidate+";")
	section, _, _ = strings.Cut(section, "\n#")
	return section
}

func checkDesignRelatedSection(t *testing.T, f *fixture, rel relatedFixture, section string, ids ...string) {
	requireText(t, section, "related_goals ["+strings.Join(ids, ", ")+"]")
	for _, id := range []string{rel.done, rel.closed, rel.active} {
		selected := false
		for _, want := range ids {
			selected = selected || id == want
		}
		role := rel.roles[id]
		if strings.Contains(section, "responsibility-"+role) != selected {
			t.Errorf("wrong responsibility selection for %s (%s): %s", id, role, section)
		}
	}
	for _, id := range ids {
		role := rel.roles[id]
		goal, err := f.db.Goal(f.ctx, id)
		designOK(t, err)
		requireText(t, section, fmt.Sprintf("G-%d %s", goal.Seq, id))
		requireText(t, section, id+" (title-"+role+"); status ", "summary: summary-"+role, "responsibility-"+role,
			"design: 있음 (theora goal show "+id+" --design으로 현재 등록본 확인)", "supply-"+role, "consume-"+role,
			"supply-contract-"+role, "consume-contract-"+role)
	}
	if strings.Contains(section, rel.done+" (") {
		requireText(t, section, rel.done+" (title-done-src); status done", "Task "+rel.done+"/"+rel.doneSupply+" done", "deps ["+rel.done+"/"+rel.doneSupply+"]")
	}
	if strings.Contains(section, rel.closed+" (") {
		requireText(t, section, rel.closed+" (title-closed-src); status closed", "Task "+rel.closed+"/"+rel.closedSupply+" blocked", "blocked_reason: closed: user choice", "deps ["+rel.done+"/"+rel.doneSupply+", "+rel.closed+"/"+rel.closedSupply+"]")
	}
	for _, text := range []string{"PRIVATE-DESIGN-LOG", "responsibility-unrelated", "recent-"} {
		if strings.Contains(section, text) {
			t.Errorf("unselected content in related context: %s", section)
		}
	}
}

func checkDesignRelatedOmitted(t *testing.T, f *fixture, rel relatedFixture, section string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		role := rel.roles[id]
		goal, err := f.db.Goal(f.ctx, id)
		designOK(t, err)
		requireText(t, section, fmt.Sprintf("G-%d %s (%s)\n본문은 앞에 실린 그대로다", goal.Seq, id, goal.Title))
		for _, absent := range []string{"summary: summary-" + role, "responsibility-" + role, "Task " + id + "/", "supply-contract-" + role, "consume-contract-" + role} {
			if strings.Contains(section, absent) {
				t.Errorf("unchanged Goal %s was attached again: %s", id, section)
			}
		}
	}
}

func caseDesignRelatedGoals(t *testing.T) {
	for index, name := range []string{"omitted", "changed", "cleared", "omitted again", "task status changed"} {
		testBody := func(t *testing.T) {
			checkDesignRelatedGoalsThrough(t, index)
		}
		t.Run(name, func(t *testing.T) { synctest.Test(t, testBody) })
	}
}

func checkDesignRelatedGoalsThrough(t *testing.T, last int) {
	// Each bubble replays its prefix because later requests assert continuation and registration history.
	f := newDesignFixture(t, nil)
	rel := seedDesignRelated(t, f)
	card := draftGoal(rel.candidate)
	card["related_goals"] = []string{rel.done, rel.closed}
	registered := registerContextDraft(t, f, 0, card)
	first := queueDesign(t, f, registered.ChatID, "review related responsibilities")
	executionSQL(t, f, "UPDATE goals SET design='' WHERE id=?", rel.unrelated)
	other := draftGoal("other-draft")
	other["related_goals"] = []string{rel.unrelated}
	_, _, err := f.db.SaveDesignTurnDraft(f.ctx, first.ChatID, first.ID, "", []byte(briefJSON(other)), f.clock.Now())
	designOK(t, err)
	before := designWorkSnapshot(t, f)
	requests := make(chan codex.Request, 1)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return designAnswer(req, "context read"), nil
	})
	for i, row := range []struct {
		name string
		ids  []string
		want []string
	}{
		{"omitted", nil, []string{rel.done, rel.closed}},
		{"changed", []string{rel.active}, []string{rel.active}},
		{"cleared", []string{}, nil},
		{"omitted again", nil, []string{rel.done, rel.closed}},
		{"task status changed", nil, []string{rel.done, rel.closed}},
	} {
		func() {
			if row.name == "task status changed" {
				executionSQL(t, f, "UPDATE tasks SET status='pending',blocked_reason='' WHERE goal_id=? AND id=?", rel.closed, rel.closedSupply)
				before = designWorkSnapshot(t, f)
			}
			card := draftGoal(rel.candidate)
			if row.ids != nil {
				card["related_goals"] = row.ids
			}
			turn := first
			if i > 0 {
				turn = queueDesign(t, f, first.ChatID, row.name)
			}
			_, revision, err := f.db.SaveDesignTurnDraft(f.ctx, turn.ChatID, turn.ID, "D-1", []byte(briefJSON(card)), f.clock.Now())
			designOK(t, err)
			designOK(t, f.e.startDesigner(f.ctx))
			finishDesigner(t, f)
			if readDesignTurn(t, f, turn).Answer != "context read" {
				t.Fatal(readDesignTurn(t, f, turn))
			}
			req := awaitSignal(t, f.waitCtx, requests)
			text := req.Items[len(req.Items)-1].Text
			requireText(t, text, fmt.Sprintf("## D-1 revision %d\n%s\n", revision, briefJSON(card)))
			section := designRelatedSection(text, rel.candidate)
			requireText(t, section, "related_goals ["+strings.Join(row.want, ", ")+"]")
			switch row.name {
			case "omitted again":
				checkDesignRelatedOmitted(t, f, rel, section, row.want...)
			case "task status changed":
				checkDesignRelatedOmitted(t, f, rel, section, rel.done)
				requireText(t, section, "summary: summary-closed-src", "responsibility-closed-src",
					"Task "+rel.closed+"/"+rel.closedSupply+" pending", "supply-contract-closed-src", "consume-contract-closed-src",
					"blocked_reason: closed: user choice", "deps ["+rel.done+"/"+rel.doneSupply+", "+rel.closed+"/"+rel.closedSupply+"]")
			default:
				checkDesignRelatedSection(t, f, rel, section, row.want...)
			}
			if i == 0 {
				requireText(t, text, "# Related goals", "Candidate other-draft; related_goals ["+rel.unrelated+"]")
				requireText(t, designRelatedSection(text, "other-draft"), "design: 없음\n")
				if chain := designChainAt(t, f, turn); chain.Prior != 0 {
					t.Fatal("expected new request after registration", chain)
				}
			} else if chain := designChainAt(t, f, turn); chain.Prior == 0 {
				t.Fatal("expected continued request", chain, f.log.String())
			}
			if designWorkSnapshot(t, f) != before {
				t.Fatal("context read changed registered work")
			}
		}()
		if i == last {
			break
		}
	}
	drafts, err := f.db.DesignDrafts(f.ctx, first.ChatID)
	designOK(t, err)
	if len(drafts) != 2 || drafts[0].ID != "D-1" || drafts[0].GoalID != rel.candidate || drafts[0].Revision != int64(last+2) || drafts[0].RegisteredRevision != 1 || drafts[0].RegisteredRun != readDesignTurn(t, f, registered).RunID {
		t.Fatal("candidate read changed registration history", drafts)
	}
}

func registerContextDraft(t *testing.T, f *fixture, chat int64, card map[string]any) store.DesignTurn {
	turn := requestDraftReview(t, f, chat, card)
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(), nil })
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	drafts, err := f.db.DesignDrafts(f.ctx, turn.ChatID)
	designOK(t, err)
	wantID, _ := card["id"].(string)
	for _, draft := range drafts {
		if (wantID == "" || draft.GoalID == wantID) && draft.GoalID != "" && draft.Revision == 1 && draft.RegisteredRevision == 1 && draft.RegisteredRun != 0 {
			return turn
		}
	}
	t.Fatal("draft registration was not recorded", drafts, readDesignTurn(t, f, turn))
	return store.DesignTurn{}
}

func caseDesignRelatedErrors(t *testing.T) {
	for _, mode := range []string{"missing target", "invalid stored list", "query failure"} {
		testBody := func(t *testing.T) {
			f := newDesignFixture(t, nil)
			rel := seedDesignRelated(t, f)
			turn := queueDesign(t, f, 0, "read related context")
			card := draftGoal(rel.candidate)
			if mode == "missing target" {
				card["related_goals"] = []string{"G-999"}
			}
			_, _, err := f.db.SaveDesignTurnDraft(f.ctx, turn.ChatID, turn.ID, "", []byte(briefJSON(card)), f.clock.Now())
			designOK(t, err)
			if mode == "invalid stored list" {
				executionSQL(t, f, `UPDATE goals SET related_goals='null' WHERE id=?`, rel.candidate)
			}
			if mode == "query failure" {
				executionSQL(t, f, "ALTER TABLE task_edges RENAME TO unavailable_edges")
			}
			designOK(t, f.e.startDesigner(f.ctx))
			finishDesigner(t, f)
			if row := readDesignTurn(t, f, turn); row.Error == "" || row.Answer != "" || f.provider.requestCount() != 0 {
				t.Fatal("related context error treated as empty", row, f.provider.requestCount())
			}
		}
		t.Run(mode, func(t *testing.T) { synctest.Test(t, testBody) })
	}
}
