package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestLanguageTalk(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	designOK(t, lang.Save(home, "en"))
	t.Run("failure notices", languageTalkFailures)
	t.Run("steer notice", languageTalkSteer)
	t.Run("new conversation", languageTalkNewChat)
	t.Run("compact notice", languageTalkCompact)
	t.Run("registration", languageTalkRegistration)
	t.Run("approval denied", func(t *testing.T) { languageTalkApproval(t, false) })
	t.Run("approval closed", func(t *testing.T) { languageTalkApproval(t, true) })
	t.Run("MCP omission", languageTalkMCP)
	t.Run("English stop", languageTalkStop)
	designOK(t, lang.Save(home, "ko"))
	t.Run("Korean title", func(t *testing.T) {
		f := newDesignFixture(t, []graph.Task{{ID: "first"}, {ID: "second"}})
		if got := f.task("goal-review").Title; got != "Goal 전체 리뷰" {
			t.Fatal(got)
		}
	})
}

func talkEnglish(t *testing.T, text string) {
	if text == "" {
		t.Fatal("missing platform text")
	}
	if strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Hangul, r) }) {
		t.Fatalf("untranslated platform text: %s", text)
	}
}

func languageTalkFailures(t *testing.T) {
	for _, tc := range []struct {
		name, kind, want string
		err              error
	}{
		{"budget", "", "token or time limit", &agent.RunError{Failure: string(graph.BudgetExhausted)}},
		{"designer", "", "designer could not answer", errors.New("failed")},
		{"review", "review", "reviewer could not answer", errors.New("failed")},
		{"review budget", "review", "review was interrupted", &agent.RunError{Failure: string(graph.BudgetExhausted)}},
		{"quota", "", "reset", &codex.ErrQuotaReached{Quota: codex.Quota{Windows: []codex.QuotaWindow{{UsedPercent: 100, ResetsAt: newClock().Now().Add(time.Hour)}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDesignFixture(t, nil)
			turn := queueDesign(t, f, 0, "user's original 글")
			turn.Kind = tc.kind
			designOK(t, f.e.finishDesignTurn(f.ctx, turn, 0, nil, store.DesignTurnMeta{}, tc.err))
			row := readDesignTurn(t, f, turn)
			talkEnglish(t, row.Error)
			requireText(t, row.Error, tc.want)
			if row.Text != turn.Text {
				t.Fatal("user text changed", row.Text)
			}
		})
	}
}

func languageTalkSteer(t *testing.T) {
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "original")
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	designOK(t, err)
	designOK(t, f.db.SetDesignTurnRun(f.ctx, turn.ID, run))
	_, err = f.db.AcceptDesignTurn(f.ctx, turn.ChatID, store.DesignTurnInput{Text: "additional", Model: turn.Model, Mode: "steer", RequestID: "steer"}, f.clock.Now())
	designOK(t, err)
	if err := f.e.publishDesignTurn(f.ctx, turn, run, designSteeredResult(), store.DesignTurnMeta{}); !errors.Is(err, store.ErrDesignSteered) {
		t.Fatal(err)
	}
	rows, err := f.db.DesignDeliveries(f.ctx, turn.ChatID)
	designOK(t, err)
	if rows[0].Delivery != "steered" || rows[0].Answer != "" {
		t.Fatal(rows)
	}
	talkEnglish(t, rows[0].Notice)
	requireText(t, rows[0].Notice, "additional instructions")
	designOK(t, f.db.FinishRun(f.ctx, run, "succeeded", "", "null", store.Usage{}, f.clock.Now()))
}

func languageTalkNewChat(t *testing.T) {
	f := newDesignFixture(t, nil)
	chat, source, err := f.db.AddDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "original 글", AcceptsChoices: true}, f.clock.Now())
	designOK(t, err)
	card := json.RawMessage(`{"questions":[{"title":"Topic","options":[{"id":"new-chat","label":"Move"},{"id":"stay","label":"Stay"}]}]}`)
	designOK(t, f.db.AnswerDesignTurn(f.ctx, source, 0, "agent's original 글", store.DesignTurnMeta{Decision: card}, f.clock.Now()))
	answer, err := f.db.AnswerDesignChoice(f.ctx, chat, source, []store.DesignAnswer{{OptionID: "new-chat"}}, store.DesignTurnInput{RequestID: "move"}, f.clock.Now())
	designOK(t, err)
	talkEnglish(t, answer.Answer)
	requireText(t, answer.Answer, "Moved to new conversation")
	if readDesignTurn(t, f, store.DesignTurn{ChatID: chat, ID: source}).Answer != "agent's original 글" {
		t.Fatal("agent text changed")
	}
}

func languageTalkCompact(t *testing.T) {
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "original")
	designOK(t, f.db.AnswerDesignTurn(f.ctx, turn.ID, 0, "answer", store.DesignTurnMeta{}, f.clock.Now()))
	designOK(t, f.db.ResetDesignChat(f.ctx, turn.ChatID, f.clock.Now()))
	id, err := f.db.RequestDesignCompact(f.ctx, turn.ChatID, f.clock.Now())
	designOK(t, err)
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	row := readDesignTurn(t, f, store.DesignTurn{ChatID: turn.ChatID, ID: id})
	if row.Text != "Compact" || row.Answer != "Compacted (0 turns)" || row.Error != "" {
		t.Fatal(row)
	}
}

func languageTalkRegistration(t *testing.T) {
	f := newDesignFixture(t, nil)
	card := draftGoal("draft")
	card["tasks"] = append(card["tasks"].([]any), map[string]any{"id": "second", "title": "second", "spec": "second", "touches": []string{"core/agent/"}})
	request := queueDesign(t, f, 0, "register this draft")
	f.provider.set("/designer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("save_draft", map[string]any{"design": reviewDraftText, "goal": card})), nil
		}
		return response(toolCall("reply", map[string]any{"text": "agent 원문", "draft_action": &agent.DraftAction{Action: "register", Goal: "draft", Revision: 1}})), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	first := readDesignTurn(t, f, request)
	if first.Answer != "agent 원문" {
		t.Fatal(first)
	}
	talkEnglish(t, first.Notice)
	next, err := f.db.PendingDesignTurn(f.ctx)
	designOK(t, err)
	if next == nil || next.Kind != "review" || next.Text != "설계 리뷰 · draft r1" {
		t.Fatal(next)
	}
	turn := *next
	f.e.deps.RegisterGoal = func(context.Context, []byte) (string, error) { return "issue unavailable", nil }
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(), nil })
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	talkEnglish(t, row.Notice)
	requireText(t, row.Notice, "Registered Goal draft", "Issue warning", "theora goal issue draft")
	if !strings.HasPrefix(row.Answer, "설계 리뷰 r1: PASS.") {
		t.Fatal("review heading is not the canonical original", row.Answer)
	}
	tasks, err := f.db.Tasks(f.ctx, "draft")
	designOK(t, err)
	found := false
	for _, task := range tasks {
		if task.ID == "goal-review" {
			found = true
			if task.Title != "Whole-Goal review" {
				t.Fatal(task.Title)
			}
		}
	}
	if !found {
		t.Fatal("missing goal-review")
	}
}

func languageTalkApproval(t *testing.T, closed bool) {
	f, chat := newAssistantFixture(t)
	f.writeSettings(`{"assistant":{"mode":"sandbox","folders":[],"rules":[{"kind":"run","target":["theora","status"],"outside":true,"action":"ask"}],"detect_threshold":0.8}}`)
	clock := chatAskClock{testClock: f.clock, entered: make(chan struct{}), release: make(chan struct{})}
	f.e.deps.Clock = clock
	f.e.deps.Judge = &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) {
		return nil, errors.New("judge unavailable")
	}}
	path := filepath.Join(f.dir, "action.txt")
	turn := queueAssistant(t, f, chat, "show status")
	output := make(chan string, 1)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			if closed {
				return response(toolCall("write_file", map[string]any{"path": path, "content": "not written"})), nil
			}
			return response(toolCall("run", map[string]any{"argv": []string{"theora", "status"}, "outside": true})), nil
		}
		for _, item := range req.Items {
			if item.Kind == "function_call_output" {
				output <- item.Output
			}
		}
		return response(toolCall("reply", map[string]any{"text": "not executed"})), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	awaitSignal(t, f.waitCtx, clock.entered)
	asks, err := f.db.PendingAssistantAsks(f.ctx)
	designOK(t, err)
	if len(asks) != 1 {
		t.Fatal(asks)
	}
	want := "user denied approval"
	if closed {
		f.write("action.txt", "changed while waiting")
		want = "target changed or the request was interrupted"
	} else {
		_, err = f.db.DecideAssistantAsk(f.ctx, asks[0].RunID, asks[0].Seq, "deny", "human", f.clock.Now())
		designOK(t, err)
	}
	close(clock.release)
	finishDesigner(t, f)
	text := awaitSignal(t, f.waitCtx, output)
	talkEnglish(t, text)
	requireText(t, text, "tool_denied:", want)
	row := readDesignTurn(t, f, turn)
	events, err := f.db.Events(f.ctx, row.RunID)
	designOK(t, err)
	found := false
	for _, event := range events {
		if event.Kind != agent.ToolResult {
			continue
		}
		var value struct {
			CallID string `json:"call_id"`
			Output string
		}
		designOK(t, json.Unmarshal([]byte(event.Payload), &value))
		if value.CallID == "run" || value.CallID == "write_file" {
			found = true
			talkEnglish(t, value.Output)
			requireText(t, value.Output, want)
		}
	}
	if !found || row.Answer != "not executed" || row.Error != "" {
		t.Fatal("missing logged failure or final answer", row)
	}
}

func languageTalkMCP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg struct {
			ID     json.RawMessage
			Method string
			Params struct{ ProtocolVersion string }
		}
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if len(msg.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch msg.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": msg.Params.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "fixture", "version": "1"}}
		case "tools/list":
			result = json.RawMessage(`{"tools":[{"name":"image","inputSchema":{"type":"object"}}]}`)
		case "tools/call":
			result = json.RawMessage(`{"content":[{"type":"image","mimeType":"image/png","data":""}]}`)
		default:
			result = map[string]any{}
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	ctx := testContext(t)
	session, states := agent.OpenMCP(ctx, []agent.MCPServer{{Name: "fixture", URL: server.URL}})
	defer func() { designOK(t, session.Close()) }()
	if len(states) != 1 || states[0].State != "connected" {
		t.Fatal(states)
	}
	out := session.Call(ctx, "mcp__fixture__image", `{}`)
	if out != "[image omitted]" {
		t.Fatal(out)
	}
}

func languageTalkStop(t *testing.T) {
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "stop this")
	started := make(chan struct{})
	f.provider.set("/designer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(started)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	designOK(t, f.e.startDesigner(f.ctx))
	awaitSignal(t, f.waitCtx, started)
	stopDesign(t, f, turn)
	designOK(t, f.e.stopDesigner(f.ctx))
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	if row.Error != "사용자가 생성을 정지했습니다." {
		t.Fatal(row)
	}
	run, err := f.db.LastRun(f.ctx, designRef(), "design")
	designOK(t, err)
	if run.Status != "interrupted" || run.Failure != graph.Interrupted {
		t.Fatal("stop was not cancellation", run)
	}
}
