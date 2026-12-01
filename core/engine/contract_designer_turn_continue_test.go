package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestDesignConversation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	checkInputs(t, []contractInput{
		{"DesignerStopOnlyThatChat", caseDesignerStopOnlyThatChat},
		{"DesignerDeletedChat", caseDesignerDeletedChat},
		{"DesignerContinuesTurn", caseDesignerContinuesTurn},
		{"DraftCarry", checkDesignDraftCarry},
		{"DraftCompaction", checkDesignDraftCompaction},
		{"DesignerOtherModelWindow", caseDesignerOtherModelWindow},
		{"DesignerContinuesPriorTurn", caseDesignerContinuesPriorTurn},
		{"TurnRunLink", caseTurnRunLink},
		{"HandoverHistory", checkDesignHandoverCarry},
		{"DesignerChatCacheExpiry", caseDesignerChatCacheExpiry},
	})
}

func caseDesignerContinuesPriorTurn(t *testing.T) {
	for _, mode := range []string{"stable", "changed", "back", "plain reply"} {
		t.Run(mode, fixtureBubble(func(t *testing.T) { checkDesignInheritedReads(t, mode) }))
	}
	t.Run("fresh boundaries", checkDesignFreshBoundaries)
	t.Run("restart", checkDesignTurnRestart)
	t.Run("review answers", checkDesignInterveningReview)
	t.Run("memory", checkDesignTurnMemory)
	t.Run("contract snapshot", checkDesignContractSnapshot)
	t.Run("reset in flight", checkDesignResetInFlight)
	t.Run("packet checkpoint changed", checkDesignPacketReset)
	t.Run("exposure", checkDesignExposureCarry)
	t.Run("image limits", checkDesignImageLimits)
	t.Run("revise", checkDesignReviseCarry)
}

func designAnswer(req codex.Request, text string) codex.Response {
	r := response(toolCall("reply", map[string]any{"text": text}))
	r.Provider, r.Model = req.Provider, req.Model
	return r
}

func designChainAt(t *testing.T, f *fixture, turn store.DesignTurn) *designChain {
	events, err := f.db.Events(f.ctx, readDesignTurn(t, f, turn).RunID)
	designOK(t, err)
	chain, err := designChainFromEvents(events)
	designOK(t, err)
	requests, err := RunRequests(events)
	designOK(t, err)
	index, recorded := 0, false
	for _, event := range events {
		if event.Kind == agent.Note && strings.Contains(event.Payload, `"chat_chain"`) {
			recorded = true
		}
		if event.Kind == agent.ModelRequest {
			request := requests[index]
			index++
			if !request.Refresh && !agent.CheckpointRequest(request) && !recorded {
				t.Fatal("main request preceded chat_chain", events)
			}
		}
	}
	if chain == nil {
		t.Fatal("missing chat_chain", events)
	}
	return chain
}

func designRunEvents(t *testing.T, f *fixture, turn store.DesignTurn) []store.Event {
	events, err := f.db.Events(f.ctx, readDesignTurn(t, f, turn).RunID)
	designOK(t, err)
	return events
}

func checkDesignInheritedReads(t *testing.T, mode string) {
	changedReads := mode == "changed" || mode == "back"
	f := newDesignFixture(t, nil)
	old := queueDesign(t, f, 0, "older conversation")
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	designOK(t, err)
	designOK(t, f.db.AnswerDesignTurn(f.ctx, old.ID, run, "older answer", store.DesignTurnMeta{}, f.clock.Now()))
	designOK(t, f.db.FinishRun(f.ctx, run, "succeeded", "", "null", f.clock.Now()))
	checkpoint := `{"notes":["kept checkpoint"]}`
	designOK(t, f.db.CompactDesignChat(f.ctx, old.ChatID, checkpoint, nil, false, 0, f.clock.Now()))
	first := queueDesign(t, f, old.ChatID, "read once")
	path := filepath.Join(f.dir, "read.txt")
	f.write("read.txt", "A\n")
	requests := make(chan codex.Request, 4)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requests <- req
		if n == 0 {
			if mode == "back" {
				if err := os.WriteFile(path, []byte("B\n"), 0600); err != nil {
					t.Error(err)
					return codex.Response{}, err
				}
			}
			r := response(toolCall("read_file", map[string]any{"path": path}))
			r.Provider, r.Model = req.Provider, req.Model
			return r, nil
		}
		if mode == "plain reply" && n == 1 {
			r := response(codex.Item{Kind: "message", Role: "assistant", Text: "answer 1"})
			r.Provider, r.Model = req.Provider, req.Model
			return r, nil
		}
		return designAnswer(req, fmt.Sprintf("answer %d", n)), nil
	})
	f.tick()
	finishDesigner(t, f)
	awaitSignal(t, f.waitCtx, requests)
	last := awaitSignal(t, f.waitCtx, requests)
	prior, _, err := conversationFromEvents(designRunEvents(t, f, first))
	designOK(t, err)
	wantPrior := append(append([]codex.Item(nil), last.Items...), toolCall("reply", map[string]any{"text": "answer 1"}), codex.Item{Kind: "function_call_output", CallID: "reply", Output: "ok"})
	if mode == "plain reply" {
		wantPrior = append(append([]codex.Item(nil), last.Items...), codex.Item{Kind: "message", Role: "assistant", Text: "answer 1"})
	}
	if briefJSON(prior.Items) != briefJSON(wantPrior) {
		t.Fatal("last request, answer or tool result lost", briefJSON(prior.Items), briefJSON(wantPrior))
	}
	first = readDesignTurn(t, f, first)
	saved, err := f.db.LastRun(f.ctx, designRef(), "design")
	designOK(t, err)
	var fields map[string]any
	designOK(t, json.Unmarshal([]byte(saved.Result), &fields))
	if !reflect.DeepEqual(fields, map[string]any{"action": "reply", "text": "answer 1"}) || first.Answer != "answer 1" {
		t.Fatal("reply result or saved answer changed", saved.Result, first)
	}
	chain := designChainAt(t, f, first)
	checkDesignChain(t, chain, first.RunID, 0, designCheckpointHash(checkpoint), []int64{old.ID, first.ID})
	if changedReads {
		f.write("read.txt", "A changed\n")
		if mode == "back" {
			f.write("read.txt", "A\n")
		}
	}
	f.writeSettings(`{"assistant":{"name":"새 이름","mode":"sandbox","folders":[],"rules":[],"detect_threshold":0.65}}`)
	second := queueDesign(t, f, first.ChatID, "next input")
	f.tick()
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, second); row.Answer == "" {
		t.Fatal(row, f.log.String())
	}
	next := awaitSignal(t, f.waitCtx, requests)
	checkDesignPrefix(t, next, prior.Items, "# Turn\n")
	message := next.Items[len(next.Items)-1].Text
	requireText(t, message, "네 이름: 새 이름", "지금:", "모드:", "지정 폴더:", "메모리 폴더:", "프로젝트 경로:", "## Base:", "## Message\nnext input", "## Draft", "## Goals", "## Finish", "검색·명령·웹·MCP 결과는 다시 확인하지 않았다.")
	if strings.Contains(message, "전에 읽은 결과가 지금과 다르다") != changedReads {
		t.Fatal(message)
	}
	if changedReads {
		requireText(t, message, path)
	}
	for _, event := range designRunEvents(t, f, second) {
		if event.Kind == agent.ToolCall && strings.Contains(event.Payload, "read_file") {
			t.Fatal("probe recorded a tool call", event)
		}
	}
	nextChain := designChainAt(t, f, second)
	checkDesignChain(t, nextChain, chain.Start, first.RunID, chain.Checkpoint, append(chain.Turns, second.ID))
	third := queueDesign(t, f, first.ChatID, "third input")
	f.tick()
	finishDesigner(t, f)
	awaitSignal(t, f.waitCtx, requests)
	thirdChain := designChainAt(t, f, third)
	checkDesignChain(t, thirdChain, chain.Start, readDesignTurn(t, f, second).RunID, chain.Checkpoint, append(nextChain.Turns, third.ID))
}

func checkDesignChain(t *testing.T, chain *designChain, start, prior int64, checkpoint string, turns []int64) {
	if chain.Start != start || chain.Prior != prior || chain.Checkpoint != checkpoint || !reflect.DeepEqual(chain.Turns, turns) {
		t.Fatal(chain, start, prior, checkpoint, turns)
	}
}

func checkDesignPrefix(t *testing.T, req codex.Request, prior []codex.Item, heading string) {
	if len(req.Items) != len(prior)+1 || !reflect.DeepEqual(req.Items[:len(prior)], prior) {
		t.Fatalf("conversation prefix changed: got %s want %s", briefJSON(req.Items), briefJSON(prior))
	}
	if tail := req.Items[len(req.Items)-1]; tail.Role != "user" || !strings.HasPrefix(tail.Text, heading) {
		t.Fatal(tail)
	}
}

func checkDesignFreshBoundaries(t *testing.T) {
	for _, mode := range []string{"provider", "model", "instructions", "tools", "large answer", "failed", "stopped", "steered", "missing chain", "conversation absent", "bad conversation", "reset", "checkpoint"} {
		t.Run(mode, fixtureBubble(func(t *testing.T) { checkDesignFreshBoundary(t, mode) }))
	}
}

func checkDesignFreshBoundary(t *testing.T, mode string) {
	f := newDesignFixture(t, nil)
	var first store.DesignTurn
	if mode == "tools" {
		var chat int64
		f, chat, _ = assistantMCPFixture(t, .65)
		first = queueDesign(t, f, chat, "first")
	} else {
		first = queueDesign(t, f, 0, "first")
	}
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		text := "first answer"
		if mode == "large answer" {
			text = strings.Repeat("x", 200000)
		}
		r := designAnswer(req, text)
		if mode == "large answer" {
			r.Usage.Input = 100000
		}
		return r, nil
	})
	f.tick()
	finishDesigner(t, f)
	first = readDesignTurn(t, f, first)
	applyDesignBoundary(t, f, first, mode)
	next := queueDesign(t, f, first.ChatID, "next")
	if mode == "provider" || mode == "model" {
		model := `{"provider":"codex","model":"designer","context_tokens":166667}`
		if mode == "provider" {
			model = `{"provider":"claude","model":"designer","context_tokens":166667}`
		} else {
			model = `{"provider":"codex","model":"other","context_tokens":166667}`
		}
		executionSQL(t, f, fmt.Sprintf("UPDATE design_turns SET model='%s' WHERE id=%d", model, next.ID))
	}
	if mode == "large answer" {
		executionSQL(t, f, fmt.Sprintf("UPDATE design_turns SET model='%s' WHERE id=%d", `{"provider":"codex","model":"designer","context_tokens":100000}`, next.ID))
	}
	requests := make(chan codex.Request, 1)
	script := func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return designAnswer(req, "done"), nil
	}
	f.provider.set("/designer", script)
	f.provider.set("/other", script)
	f.tick()
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, next); row.Error != "" {
		t.Fatal(row, f.log.String())
	}
	req := awaitSignal(t, f.waitCtx, requests)
	if len(req.Items) != 1 || !strings.HasPrefix(req.Items[0].Text, "# Chat\n") {
		t.Fatal("expected fresh packet", briefJSON(req.Items))
	}
	requireText(t, f.log.String(), "design turn starts fresh", `"reason":`)
	chain := designChainAt(t, f, next)
	if chain.Start != readDesignTurn(t, f, next).RunID || chain.Prior != 0 {
		t.Fatal(chain)
	}
}

func applyDesignBoundary(t *testing.T, f *fixture, first store.DesignTurn, mode string) {
	switch mode {
	case "instructions":
		f.write(".theora/roles/designer/agent.md", strings.Repeat("Changed role instructions. ", 200))
	case "tools":
		f.e.deps.openMCP = nil
	case "failed":
		executionSQL(t, f, fmt.Sprintf("UPDATE design_turns SET error='failed' WHERE id=%d", first.ID))
	case "stopped":
		executionSQL(t, f, fmt.Sprintf("UPDATE design_turns SET error='%s' WHERE id=%d", store.DesignTurnStopped, first.ID))
	case "steered":
		executionSQL(t, f, fmt.Sprintf("UPDATE design_turns SET answer='',notice='steered',delivery='steered' WHERE id=%d", first.ID))
	case "missing chain":
		executionSQL(t, f, fmt.Sprintf("DELETE FROM events WHERE run_id=%d AND kind='note' AND payload LIKE '%%chat_chain%%'", first.RunID))
	case "conversation absent":
		executionSQL(t, f, fmt.Sprintf("DELETE FROM events WHERE run_id=%d AND kind<>'note'", first.RunID))
	case "bad conversation":
		designOK(t, f.db.AppendEvent(f.ctx, first.RunID, agent.ModelRequest, "{", f.clock.Now()))
	case "reset":
		designOK(t, f.db.ResetDesignChat(f.ctx, first.ChatID, f.clock.Now()))
	case "checkpoint":
		designOK(t, f.db.CompactDesignChat(f.ctx, first.ChatID, `{"notes":["changed"]}`, nil, false, 0, f.clock.Now()))
	}
}

func checkDesignTurnRestart(t *testing.T) {
	for _, mode := range []string{"before request", "after request", "reset after request", "changed read", "expired cache"} {
		t.Run(mode, fixtureBubble(func(t *testing.T) { checkDesignInterruptedTurn(t, mode) }))
	}
}

func checkDesignInterruptedTurn(t *testing.T, mode string) {
	f := newDesignFixture(t, nil)
	first := queueDesign(t, f, 0, "first")
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return designAnswer(req, "first answer"), nil
	})
	f.tick()
	finishDesigner(t, f)
	first = readDesignTurn(t, f, first)
	next := queueDesign(t, f, first.ChatID, "second")
	path := filepath.Join(f.dir, "read.txt")
	f.write("read.txt", "before")
	if mode == "before request" {
		claimDesignInput(t, f, next)
		reopenDesignQueue(t, f)
	} else if mode == "expired cache" {
		interruptDesignCachedTool(t, f, next)
		f.clock.advance(6 * time.Minute)
	} else {
		interruptAssistant(t, f, next, "closed interrupted", toolCall("read_file", map[string]any{"path": path}))
		if mode == "reset after request" {
			designOK(t, f.db.ResetDesignChat(f.ctx, next.ChatID, f.clock.Now()))
		}
		if mode == "changed read" {
			f.write("read.txt", "after")
		}
	}
	before := readDesignTurn(t, f, next)
	var prior *agent.Conversation
	if mode != "before request" {
		var err error
		prior, _, err = conversationFromEvents(designRunEvents(t, f, next))
		designOK(t, err)
	} else {
		var err error
		prior, _, err = conversationFromEvents(designRunEvents(t, f, first))
		designOK(t, err)
	}
	requests := make(chan codex.Request, 1)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return designAnswer(req, "finished"), nil
	})
	f.tick()
	finishDesigner(t, f)
	req := awaitSignal(t, f.waitCtx, requests)
	if mode == "reset after request" {
		if len(req.Items) != 1 || !strings.HasPrefix(req.Items[0].Text, "# Chat\n") {
			t.Fatal(req.Items)
		}
	} else {
		heading := "# Restart\n"
		if mode == "before request" {
			heading = "# Turn\n"
		}
		checkDesignPrefix(t, req, prior.Items, heading)
		if mode == "changed read" {
			requireText(t, req.Items[len(req.Items)-1].Text, "## Base:", path, "전에 읽은 결과가 지금과 다르다")
		}
	}
	chain := designChainAt(t, f, next)
	if mode != "reset after request" && chain.Start != designChainAt(t, f, first).Start {
		t.Fatal(chain)
	}
	if row := readDesignTurn(t, f, next); row.RunID == before.RunID || row.Answer != "finished" {
		t.Fatal(row)
	}
}

func interruptDesignCachedTool(t *testing.T, f *fixture, turn store.DesignTurn) {
	entered := make(chan struct{})
	f.e.deps.ApprovedCommand = func(ctx context.Context, _ string, _ []string, _ gate.Options) (gate.CommandResult, error) {
		close(entered)
		<-ctx.Done()
		return gate.CommandResult{}, ctx.Err()
	}
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		r := response(toolCall("run", map[string]any{"argv": []string{"theora", "status"}, "outside": true}))
		r.Provider, r.Model, r.CacheTTL = req.Provider, req.Model, "5m"
		return r, nil
	})
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	f.e.designers[turn.ChatID].cancel()
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	basis, err := f.e.runCacheBasis(f.ctx, row.RunID)
	designOK(t, err)
	if row.Answer != "" || row.Error != "" || basis == nil || basis.Response.CacheTTL != "5m" {
		t.Fatal("expected interrupted turn with a recorded TTL response", row, basis)
	}
}

func claimDesignInput(t *testing.T, f *fixture, turn store.DesignTurn) {
	a, err := f.e.openDesignTurn(f.ctx, turn)
	designOK(t, err)
	rows, err := f.db.DesignDeliveries(f.ctx, turn.ChatID)
	designOK(t, err)
	linked, err := f.e.linkDesigner(f.ctx, a, designDeliveryAt(rows, turn.ID))
	designOK(t, err)
	if !linked {
		t.Fatal("claim lost")
	}
}

func checkDesignInterveningReview(t *testing.T) {
	for _, verdict := range []string{"pass", "changes_requested"} {
		t.Run(verdict, fixtureBubble(func(t *testing.T) { checkDesignReviewCarry(t, verdict) }))
	}
}

func checkDesignReviewCarry(t *testing.T, verdict string) {
	f := newDesignFixture(t, nil)
	name := "Theora"
	if verdict == "changes_requested" {
		name = "나래"
		f.writeSettings(`{"assistant":{"name":"나래","mode":"sandbox","folders":[],"rules":[],"detect_threshold":0.65}}`)
	}
	first := queueDesign(t, f, 0, "prepare draft")
	requests := make(chan codex.Request, 4)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requests <- req
		if n == 0 {
			r := response(toolCall("save_draft", map[string]any{"design": "draft design", "goal": draftGoal("draft")}))
			r.Provider, r.Model = req.Provider, req.Model
			return r, nil
		}
		r := designAnswer(req, "review suggested")
		if n == 1 {
			r.Items = []codex.Item{toolCall("reply", map[string]any{"text": "review suggested", "draft_action": agent.DraftAction{Action: "review", Draft: "D-1", Revision: 1}})}
		}
		return r, nil
	})
	f.provider.set("/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		if verdict == "pass" {
			return passReview(), nil
		}
		return designReviewResponse(), nil
	})
	f.tick()
	finishDesigner(t, f)
	awaitSignal(t, f.waitCtx, requests)
	awaitSignal(t, f.waitCtx, requests)
	f.tick()
	finishDesigner(t, f)
	_, turns, err := f.db.DesignChat(f.ctx, first.ChatID)
	designOK(t, err)
	var review store.DesignTurn
	for _, row := range turns {
		if row.Kind == "review" {
			review = row
		}
	}
	if review.Answer == "" {
		t.Fatal(turns)
	}
	delivery, err := f.db.AcceptDesignTurn(f.ctx, first.ChatID, store.DesignTurnInput{Text: "user follows review", Model: first.Model, Mode: "queue", RequestID: "after-review"}, f.clock.Now())
	designOK(t, err)
	next := delivery.DesignTurn
	f.tick()
	finishDesigner(t, f)
	req := awaitSignal(t, f.waitCtx, requests)
	requireText(t, req.Items[len(req.Items)-1].Text, "네 이름: "+name+"\n", "## 그 사이 대화", name+": "+review.Answer)
	chain := designChainAt(t, f, next)
	if !containsDesignTurn(chain.Turns, review.ID) {
		t.Fatal(chain)
	}
	// A marker on an intervening review is enough to invalidate the entire carried chain.
	designOK(t, f.db.CompactDesignChat(f.ctx, first.ChatID, "", []int64{review.ID}, false, 0, f.clock.Now()))
	third := queueDesign(t, f, first.ChatID, "after review folded")
	f.tick()
	finishDesigner(t, f)
	req = awaitSignal(t, f.waitCtx, requests)
	if len(req.Items) != 1 || designChainAt(t, f, third).Start == chain.Start {
		t.Fatal(req.Items)
	}
}

func containsDesignTurn(turns []int64, id int64) bool {
	for _, value := range turns {
		if value == id {
			return true
		}
	}
	return false
}

func checkDesignTurnMemory(t *testing.T) {
	for _, selected := range []bool{true, false} {
		t.Run(fmt.Sprint(selected), fixtureBubble(func(t *testing.T) {
			f := newDesignFixture(t, nil)
			index := "- [Topic](topic.md) — needed topic\n"
			f.write(".theora/assistant/memory/MEMORY.md", index)
			f.write(".theora/assistant/memory/topic.md", "needed topic\nTOPIC-BODY")
			f.e.deps.Judge = &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) {
				p := .1
				if selected {
					p = .9
				}
				return map[string]float64{"topic.md": p}, nil
			}}
			requests := make(chan codex.Request, 2)
			f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				requests <- req
				return designAnswer(req, "answer"), nil
			})
			first := queueDesign(t, f, 0, "first")
			f.tick()
			finishDesigner(t, f)
			req := awaitSignal(t, f.waitCtx, requests)
			requireText(t, req.Items[0].Text, index)
			next := queueDesign(t, f, first.ChatID, "next")
			f.tick()
			finishDesigner(t, f)
			req = awaitSignal(t, f.waitCtx, requests)
			text := req.Items[len(req.Items)-1].Text
			if !strings.HasPrefix(text, "# Turn\n") || strings.Contains(text, index) || strings.Contains(text, "## Memory\n") != selected || strings.Contains(text, "TOPIC-BODY") != selected {
				t.Fatal(text)
			}
			if !containsDesignTurn(designChainAt(t, f, next).Turns, first.ID) {
				t.Fatal("memory path started fresh")
			}
		}))
	}
}

func checkDesignContractSnapshot(t *testing.T) { synctest.Test(t, bubblecheckDesignContractSnapshot) }

func bubblecheckDesignContractSnapshot(t *testing.T) {
	f := newDesignFixture(t, nil)
	f.write(".theora/assistant/memory/MEMORY.md", "- [Topic](topic.md) — topic\n")
	f.write(".theora/assistant/memory/topic.md", "topic")
	selections := 0
	changed := false
	f.e.deps.Judge = &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) {
		selections++
		if selections == 2 {
			if err := os.WriteFile(filepath.Join(f.dir, ".theora", "roles", "designer", "agent.md"), []byte(strings.Repeat("Use the newly selected role contract. ", 160)), 0600); err != nil {
				t.Error(err)
				return nil, err
			}
			changed = true
		}
		return map[string]float64{"topic.md": .9}, nil
	}}
	requests := make(chan codex.Request, 3)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return designAnswer(req, "answer"), nil
	})
	first := queueDesign(t, f, 0, "first")
	f.tick()
	finishDesigner(t, f)
	original := awaitSignal(t, f.waitCtx, requests)
	prior, _, err := conversationFromEvents(designRunEvents(t, f, first))
	designOK(t, err)
	next := queueDesign(t, f, first.ChatID, "next")
	f.tick()
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, next); row.Answer != "answer" {
		t.Fatal(row, f.log.String())
	}
	actual := awaitSignal(t, f.waitCtx, requests)
	if !changed || selections != 2 {
		t.Fatal("contract must change during continuation memory selection", changed, selections)
	}
	checkDesignPrefix(t, actual, prior.Items, "# Turn\n")
	if actual.Instructions != original.Instructions || !reflect.DeepEqual(actual.Tools, original.Tools) {
		t.Fatalf("compared contract differs from transmitted contract: instructions=%t tools=%t", actual.Instructions != original.Instructions, !reflect.DeepEqual(actual.Tools, original.Tools))
	}
	third := queueDesign(t, f, first.ChatID, "after contract change")
	f.tick()
	finishDesigner(t, f)
	later := awaitSignal(t, f.waitCtx, requests)
	if later.Instructions == original.Instructions || len(later.Items) != 1 || designChainAt(t, f, third).Start == designChainAt(t, f, next).Start {
		t.Fatal("next run must read the new contract", later.Items)
	}
	requireText(t, later.Instructions, "Use the newly selected role contract.")
}

func checkDesignPacketReset(t *testing.T) {
	for _, mode := range []string{"reset", "compact"} {
		t.Run(mode, fixtureBubble(func(t *testing.T) {
			f := newDesignFixture(t, nil)
			first := queueDesign(t, f, 0, "first")
			checkpoint := `{"notes":["original checkpoint"]}`
			designOK(t, f.db.CompactDesignChat(f.ctx, first.ChatID, checkpoint, nil, false, 0, f.clock.Now()))
			f.write(".theora/assistant/memory/MEMORY.md", "- [Topic](topic.md) — topic\n")
			f.write(".theora/assistant/memory/topic.md", "topic")
			changed := false
			f.e.deps.Judge = &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) {
				if !changed {
					changed = true
					var err error
					if mode == "reset" {
						err = f.db.ResetDesignChat(f.ctx, first.ChatID, f.clock.Now())
					} else {
						err = f.db.CompactDesignChat(f.ctx, first.ChatID, `{"notes":["new checkpoint"]}`, nil, false, 1, f.clock.Now())
					}
					if err != nil {
						t.Error(err)
						return nil, err
					}
				}
				return map[string]float64{"topic.md": .9}, nil
			}}
			requests := make(chan codex.Request, 2)
			f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				requests <- req
				return designAnswer(req, "answer"), nil
			})
			f.tick()
			finishDesigner(t, f)
			req := awaitSignal(t, f.waitCtx, requests)
			requireText(t, req.Items[0].Text, "original checkpoint")
			if !changed || !readDesignTurn(t, f, first).CompactedAt.IsZero() || designChainAt(t, f, first).Checkpoint != designCheckpointHash(checkpoint) {
				t.Fatal("fixture must change only checkpoint while packet is built")
			}
			next := queueDesign(t, f, first.ChatID, "next")
			f.tick()
			finishDesigner(t, f)
			req = awaitSignal(t, f.waitCtx, requests)
			if len(req.Items) != 1 || designChainAt(t, f, next).Start == designChainAt(t, f, first).Start {
				t.Fatal("checkpoint mismatch continued", req.Items)
			}
		}))
	}
}

func checkDesignResetInFlight(t *testing.T) { synctest.Test(t, bubblecheckDesignResetInFlight) }

func bubblecheckDesignResetInFlight(t *testing.T) {
	f := newDesignFixture(t, nil)
	requests := make(chan codex.Request, 3)
	entered, release := make(chan struct{}), make(chan struct{})
	f.provider.set("/designer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		requests <- req
		if n == 1 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
		}
		return designAnswer(req, "answer"), nil
	})
	first := queueDesign(t, f, 0, "first")
	f.tick()
	finishDesigner(t, f)
	awaitSignal(t, f.waitCtx, requests)
	second := queueDesign(t, f, first.ChatID, "second")
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	req := awaitSignal(t, f.waitCtx, requests)
	if !strings.HasPrefix(req.Items[len(req.Items)-1].Text, "# Turn\n") {
		t.Fatal(req.Items)
	}
	designOK(t, f.db.ResetDesignChat(f.ctx, first.ChatID, f.clock.Now()))
	close(release)
	finishDesigner(t, f)
	if chain := designChainAt(t, f, second); chain.Start != readDesignTurn(t, f, first).RunID {
		t.Fatal(chain)
	}
	third := queueDesign(t, f, first.ChatID, "third")
	f.tick()
	finishDesigner(t, f)
	req = awaitSignal(t, f.waitCtx, requests)
	if len(req.Items) != 1 || designChainAt(t, f, third).Start == designChainAt(t, f, second).Start {
		t.Fatal(req.Items)
	}
}
