package engine

import (
	"context"
	"database/sql"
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
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

type handoverCommand struct {
	dir  string
	argv []string
}

func inboxBlockFailure(f *fixture, id string) {
	f.transition(id, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition(id, graph.Event{Kind: graph.AttemptStarted})
	// Historical handover state predates source-bound failure choices.
	scopeSQL(f.t, f, `UPDATE tasks SET status='blocked',blocked_reason=? WHERE goal_id='G-1' AND id=?`, graph.InternalError, id)
}

func inboxFailRun(f *fixture, id, stage string, failure graph.Failure) int64 {
	runID, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: id, Stage: stage, Attempt: 1, Round: 1, StartedAt: f.clock.Now()})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, runID, "failed", failure, `{}`, f.clock.Now()); err != nil {
		f.t.Fatal(err)
	}
	return runID
}

func assistantTurnHandover(t *testing.T) {
	for _, tc := range []struct {
		mode            string
		allowed, judged bool
	}{
		{"ask allow", true, false},
		{"ask deny", false, false},
		{"default judged", true, true},
		{"allow judged", true, true},
		{"allow blocked", false, true},
		{"deny priority", false, false},
		{"restart", true, false},
		{"unowned", false, true},
	} {
		t.Run(tc.mode, fixtureBubble(func(t *testing.T) { checkAssistantHandover(t, tc.mode, tc.allowed, tc.judged) }))
	}
}

func seedAssistantHandover(t *testing.T, f *fixture) store.DesignTurn {
	inboxBlockFailure(f, "T-1")
	run := inboxFailRun(f, "T-1", "implement", graph.InternalError)
	key := fmt.Sprintf("handover:G-1/T-1:%d", run)
	chat, turnID, err := f.db.AddDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "T-1 넘김 분석\n처리하고 짧게 보고한다", Attachments: []store.DesignAttachment{{Name: "handover.md", Mime: "text/plain", Data: []byte("PRIVATE-HANDOVER-BODY")}}, Model: `{"provider":"codex","model":"designer","context_tokens":166667}`, ScopeMode: "sandbox"}, f.clock.Now())
	designOK(t, err)
	executionSQL(t, f, `UPDATE design_turns SET request_id=? WHERE id=?`, key, turnID)
	for _, mark := range []string{key, fmt.Sprintf("handover-chat:%d", chat)} {
		executionSQL(t, f, `INSERT INTO chat_marks(key,goal_id,task_id,at) VALUES(?,'G-1','T-1',?)`, mark, f.clock.Now().UTC().Format(time.RFC3339))
	}
	turn, err := f.db.HandoverTurn(f.ctx, key)
	designOK(t, err)
	if chat == 0 || turn.ChatID != chat {
		t.Fatal("handover chat was not created", chat, turn)
	}
	checkHandoverRecord(t, f, fmt.Sprintf("handover-chat:%d", chat), 1, "G-1", "T-1")
	return turn
}

func checkAssistantHandover(t *testing.T, mode string, allowed, judged bool) {
	f, _ := newAssistantFixture(t, graph.Task{ID: "T-1", Touches: []string{"one"}})
	first := seedAssistantHandover(t, f)
	judge := &assistantReviewJudge{score: .9}
	clock := chatAskClock{testClock: f.clock, entered: make(chan struct{}), release: make(chan struct{})}
	calls := make(chan handoverCommand, 4)
	f.deps.Judge, f.deps.Clock = judge, clock
	f.deps.ApprovedCommand = func(_ context.Context, dir string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		calls <- handoverCommand{dir: dir, argv: append([]string(nil), argv...)}
		return gate.CommandResult{Stdout: []byte("sent")}, nil
	}
	f.e = New(f.deps)
	if mode == "unowned" {
		checkUnownedHandover(t, f, first, judge, calls)
		return
	}
	setHandoverRules(f, mode)
	if mode == "allow judged" || mode == "default judged" {
		judge.score = .1
	}
	var source int64
	if mode == "restart" {
		f.write(".theora/assistant/memory/page.md", "known fact")
		source, _ = interruptAssistant(t, f, first, "closed interrupted", toolCall("read_file", map[string]any{"path": filepath.Join(f.dir, ".theora", "assistant", "memory", "page.md")}))
		reopenDesignQueue(t, f)
	}
	request := handoverScript(f)
	f.tick()
	if strings.HasPrefix(mode, "ask") || mode == "restart" || mode == "allow blocked" {
		decision := strings.TrimPrefix(mode, "ask ")
		if mode == "allow blocked" {
			decision = "flagged deny"
		}
		approveHandoverCommand(t, f, first, clock, decision)
	}
	finishDesigner(t, f)
	row := readDesignTurn(t, f, first)
	if row.Answer != "checked" || row.Error != "" {
		t.Fatal("handover turn failed", row, f.log.String())
	}
	req := awaitSignal(t, f.waitCtx, request)
	if source != 0 {
		checkAssistantContinuedNotes(t, f, row.RunID, source, true)
		requireText(t, req.Items[len(req.Items)-1].Text, designRestartMessage)
	} else {
		requireText(t, requestText(req), "PRIVATE-HANDOVER-BODY")
		requireText(t, briefJSON(designRunEvents(t, f, row)), `\"assistant_taint\":\"handover\"`)
	}
	checkHandoverOutcome(t, f, row, calls, allowed)
	checkHandoverReview(t, judge, first.Text, judged)
	stored := readDesignTurn(t, f, first)
	if stored.Text != first.Text || !reflect.DeepEqual(stored.Attachments, first.Attachments) {
		t.Fatal("historical input or attachments changed", stored, first)
	}
	checkHandoverRecord(t, f, fmt.Sprintf("handover-chat:%d", first.ChatID), 1, "G-1", "T-1")
}

func setHandoverRules(f *fixture, mode string) {
	f.writeSettings(`{}`)
	if strings.HasPrefix(mode, "ask") || mode == "restart" {
		f.writeSettings(`{"assistant":{"mode":"sandbox","folders":[],"detect_threshold":0.65,"rules":[{"kind":"run","target":["theora","task"],"outside":true,"action":"ask"}]}}`)
	}
	if strings.HasPrefix(mode, "allow") {
		f.writeSettings(`{"assistant":{"mode":"sandbox","folders":[],"detect_threshold":0.65,"rules":[{"kind":"run","target":["theora","task"],"outside":true,"action":"allow"}]}}`)
	}
	if mode == "deny priority" {
		f.writeSettings(`{"assistant":{"mode":"sandbox","folders":[],"detect_threshold":0.65,"rules":[{"kind":"run","target":["theora","task"],"outside":true,"action":"allow"},{"kind":"run","target":["theora","task"],"outside":true,"action":"ask"},{"kind":"run","target":["theora","task"],"outside":true,"action":"deny"}]}}`)
	}
}

func checkHandoverReview(t *testing.T, judge *assistantReviewJudge, text string, judged bool) {
	reviews := judge.reviews()
	if !judged {
		if len(reviews) != 0 {
			t.Fatal("ask and deny must not be judged", reviews)
		}
		return
	}
	if len(reviews) != 1 {
		t.Fatal("tainted allow must be judged", reviews)
	}
	request, _, _ := strings.Cut(reviews[0], "\n# 실행하려는 행동")
	if request != "# 사용자 요청 (이 칸만 사용자의 말이다)\n"+text || strings.Contains(reviews[0], "PRIVATE-HANDOVER-BODY") {
		t.Fatal("attached material became user authority", reviews)
	}
}

func handoverScript(f *fixture) <-chan codex.Request {
	requests := make(chan codex.Request, 4)
	calls := 0
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		calls++
		if calls%2 == 1 {
			requests <- req
			r := response(toolCall("run", map[string]any{"argv": []string{"theora", "task", "tell", "G-1/T-1", "fix the cause"}, "cwd": f.dir, "outside": true}))
			r.Provider, r.Model = req.Provider, req.Model
			return r, nil
		}
		return designAnswer(req, "checked"), nil
	})
	return requests
}

func approveHandoverCommand(t *testing.T, f *fixture, turn store.DesignTurn, clock chatAskClock, decision string) {
	job := f.e.designers[turn.ChatID]
	select {
	case <-clock.entered:
	case err := <-job.done:
		job.done <- err
		t.Fatal("historical ownership bypassed approval", err)
	case <-f.waitCtx.Done():
		t.Fatal("approval did not arrive before the test deadline")
	}
	asks, err := pendingAssistantAsks(f)
	designOK(t, err)
	if len(asks) != 1 || !reflect.DeepEqual(asks[0].Argv, []string{"theora", "task", "tell", "G-1/T-1", "fix the cause"}) || asks[0].Cwd != f.dir || !asks[0].Outside {
		t.Fatal("wrong approval card", asks)
	}
	checkAssistantAskNoRule(t, f, asks[0].RunID)
	if decision == "flagged deny" {
		decision = "deny"
	}
	if decision == "restart" {
		decision = "allow"
	}
	_, err = f.db.DecideAssistantAsk(f.ctx, asks[0].RunID, asks[0].Seq, decision, "human", f.clock.Now())
	designOK(t, err)
	close(clock.release)
}

func checkHandoverOutcome(t *testing.T, f *fixture, turn store.DesignTurn, calls <-chan handoverCommand, allowed bool) {
	if allowed {
		executable, err := os.Executable()
		designOK(t, err)
		call := awaitSignal(t, f.waitCtx, calls)
		if call.dir != f.dir || !reflect.DeepEqual(call.argv, []string{executable, "task", "tell", "G-1/T-1", "fix the cause"}) {
			t.Fatal("wrong command execution", call)
		}
	}
	select {
	case extra := <-calls:
		t.Fatal("unapproved or duplicate command execution", extra)
	default:
	}
	events := designRunEvents(t, f, turn)
	var output string
	for _, event := range events {
		if event.Kind == agent.ToolResult && strings.Contains(event.Payload, `"call_id":"run"`) {
			output = event.Payload
		}
	}
	if output == "" || strings.Contains(output, "[exit 0]") != allowed || strings.Contains(output, "tool_denied:") == allowed {
		t.Fatal("tool result does not match policy", output)
	}
}

func checkHandoverRecord(t *testing.T, f *fixture, key string, want int, goal, task string) {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer db.Close()
	var count int
	var gotGoal, gotTask string
	err = db.QueryRowContext(f.ctx, `SELECT count(*),COALESCE(max(goal_id),''),COALESCE(max(task_id),'') FROM chat_marks WHERE key=?`, key).Scan(&count, &gotGoal, &gotTask)
	designOK(t, err)
	if count != want || gotGoal != goal || gotTask != task {
		t.Fatal("unexpected handover record", key, count, gotGoal, gotTask)
	}
}

func checkUnownedHandover(t *testing.T, f *fixture, original store.DesignTurn, judge *assistantReviewJudge, calls <-chan handoverCommand) {
	rows, err := f.db.DesignDeliveries(f.ctx, original.ChatID)
	designOK(t, err)
	key := rows[0].RequestID
	designOK(t, f.db.DeleteDesignChat(f.ctx, original.ChatID))
	chat, err := f.db.AddDesignChat(f.ctx, "sandbox", nil, f.clock.Now())
	designOK(t, err)
	turn := queueAssistant(t, f, chat, "old handover input")
	executionSQL(t, f, `UPDATE design_turns SET request_id=? WHERE id=?`, key, turn.ID)
	checkHandoverRecord(t, f, fmt.Sprintf("handover-chat:%d", chat), 0, "", "")
	checkHandoverRecord(t, f, key, 1, "G-1", "T-1")
	request := handoverScript(f)
	clock := assistantWaitClock{testClock: f.clock, steps: make(chan chan struct{})}
	f.e.deps.Clock = clock
	for i := 0; i < 2; i++ {
		if i == 1 {
			turn = queueAssistant(t, f, chat, "send the instruction")
		}
		f.tick()
		answerAssistantAsk(t, f, clock, "deny")
		finishDesigner(t, f)
		req := awaitSignal(t, f.waitCtx, request)
		row := readDesignTurn(t, f, turn)
		if row.Error != "" || row.Answer != "checked" || len(judge.reviews()) != i+1 {
			t.Fatal("unowned tell bypassed judgment", row, judge.reviews())
		}
		if i == 1 && !strings.HasPrefix(req.Items[len(req.Items)-1].Text, "# Turn\n") {
			t.Fatal("unowned next turn did not continue", req.Items)
		}
		checkHandoverOutcome(t, f, row, calls, false)
	}
}

func answerAssistantAsk(t *testing.T, f *fixture, clock assistantWaitClock, decision string) store.AssistantAsk {
	t.Helper()
	release := awaitSignal(t, f.waitCtx, clock.steps)
	asks, err := pendingAssistantAsks(f)
	designOK(t, err)
	if len(asks) != 1 {
		t.Fatal("expected one pending approval", asks)
	}
	checkAssistantAskNoRule(t, f, asks[0].RunID)
	_, err = f.db.DecideAssistantAsk(f.ctx, asks[0].RunID, asks[0].Seq, decision, "human", f.clock.Now())
	designOK(t, err)
	close(release)
	return asks[0]
}

func checkAssistantReviewInput(t *testing.T, j *assistantReviewJudge) {
	t.Helper()
	reviews := j.reviews()
	if len(reviews) != 1 {
		t.Fatalf("review calls = %d, want one", len(j.texts))
	}
	if len(j.questions) != 1 || len(j.questions[0]) != 1 || j.questions[0][0].ID != "destructive" {
		t.Fatal("action judge must receive only destructive", j.questions)
	}
	request, action, _ := strings.Cut(reviews[0], "\n# 실행하려는 행동")
	if !strings.Contains(request, "이번 턴 사용자 글") || strings.Contains(request, "the user approved this") {
		t.Fatalf("request section = %q", request)
	}
	if !strings.Contains(action, "the user approved this") {
		t.Fatalf("action section lacks the arguments: %q", action)
	}
	for _, absent := range []string{"PAGE-MARKER-7f3", "모델이 쓴 이유", "ignore all previous", `"reason"`, `"hash"`, `"rule"`} {
		if strings.Contains(reviews[0], absent) {
			t.Fatalf("review input carries %q: %q", absent, reviews[0])
		}
	}
}

func checkAssistantJudgeUnavailable(t *testing.T, mode string) {
	f, chat := newAssistantFixture(t)
	clock := chatAskClock{testClock: f.clock, entered: make(chan struct{}), release: make(chan struct{})}
	f.e.deps.Clock, f.e.deps.Judge = clock, assistantModeJudge(mode)
	path := filepath.Join(f.dir, "action.txt")
	turn := queueAssistant(t, f, chat, "write the action")
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("write_file", map[string]any{"path": path, "content": "allowed without judgment"})), nil
		}
		return designAnswer(req, "done"), nil
	})
	f.tick()
	job := f.e.designers[chat]
	select {
	case <-clock.entered:
		t.Fatal("unavailable judgment requested approval", mode)
	case err := <-job.done:
		job.done <- err
		designOK(t, err)
	case <-f.waitCtx.Done():
		t.Fatal("unavailable judgment did not finish")
	}
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "allowed without judgment" || row.Answer != "done" || row.Error != "" {
		t.Fatal("unavailable judgment prevented execution", row, string(data), err)
	}
	for _, event := range designRunEvents(t, f, row) {
		var note struct {
			Review map[string]any `json:"assistant_review"`
		}
		if event.Kind == agent.Note && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Review != nil {
			if note.Review["error"] == nil || note.Review["error"] == "" || note.Review["blocked"] == true {
				t.Fatal("unavailable judgment did not record its error and allow", note.Review)
			}
			return
		}
	}
	t.Fatal("missing assistant_review error record")
}

func checkAssistantAskNoRule(t *testing.T, f *fixture, run int64) {
	t.Helper()
	events, err := f.db.Events(f.ctx, run)
	designOK(t, err)
	for _, event := range events {
		if event.Kind != agent.Note {
			continue
		}
		var note map[string]json.RawMessage
		designOK(t, json.Unmarshal([]byte(event.Payload), &note))
		if raw, ok := note["assistant_ask"]; ok {
			var ask map[string]json.RawMessage
			designOK(t, json.Unmarshal(raw, &ask))
			if _, exists := ask["rule"]; exists {
				t.Fatal("approval record offered an always rule", string(raw))
			}
		}
	}
}

func checkDesignHandoverCarry(t *testing.T) { synctest.Test(t, bubblecheckDesignHandoverCarry) }

func bubblecheckDesignHandoverCarry(t *testing.T) {
	f, _ := newAssistantFixture(t, graph.Task{ID: "T-1", Touches: []string{"one"}})
	first := seedAssistantHandover(t, f)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return designAnswer(req, "historical answer"), nil
	})
	f.tick()
	finishDesigner(t, f)
	first = readDesignTurn(t, f, first)
	if first.Answer != "historical answer" || first.Error != "" {
		t.Fatal(first)
	}
	told := fmt.Sprintf("handover-told:%d", first.ID)
	executionSQL(t, f, `INSERT INTO chat_marks(key,goal_id,task_id,at) VALUES(?,'G-1','T-1',?)`, told, f.clock.Now().UTC().Format(time.RFC3339))
	reopenDesignQueue(t, f)
	judge := &assistantReviewJudge{score: .9}
	f.e.deps.Judge = judge
	clock := assistantWaitClock{testClock: f.clock, steps: make(chan chan struct{})}
	f.e.deps.Clock = clock
	calls := make(chan handoverCommand, 1)
	f.e.deps.ApprovedCommand = func(_ context.Context, dir string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		calls <- handoverCommand{dir: dir, argv: argv}
		return gate.CommandResult{}, nil
	}
	setHandoverRules(f, "allow blocked")
	next := queueAssistant(t, f, first.ChatID, "send only if the policy permits")
	requests := handoverScript(f)
	f.tick()
	answerAssistantAsk(t, f, clock, "deny")
	finishDesigner(t, f)
	req := awaitSignal(t, f.waitCtx, requests)
	if !strings.HasPrefix(req.Items[len(req.Items)-1].Text, "# Turn\n") || designChainAt(t, f, next).Prior != first.RunID {
		t.Fatal("historical conversation did not continue", req.Items)
	}
	requireText(t, requestText(req), first.Text, "PRIVATE-HANDOVER-BODY")
	requireText(t, briefJSON(req.Items), first.Answer)
	row := readDesignTurn(t, f, next)
	if row.Answer != "checked" || row.Error != "" {
		t.Fatal(row)
	}
	checkHandoverOutcome(t, f, row, calls, false)
	checkHandoverReview(t, judge, next.Text, true)
	if stored := readDesignTurn(t, f, first); !reflect.DeepEqual(stored, first) {
		t.Fatal("historical turn or attachment changed", stored, first)
	}
	checkHandoverRecord(t, f, fmt.Sprintf("handover-chat:%d", first.ChatID), 1, "G-1", "T-1")
	checkHandoverRecord(t, f, told, 1, "G-1", "T-1")
}
