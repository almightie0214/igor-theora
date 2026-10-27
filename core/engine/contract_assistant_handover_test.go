package engine

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type handoverCommand struct {
	dir  string
	argv []string
}

func assistantTurnHandover(t *testing.T) {
	for _, mode := range []string{"first and next", "restart", "unowned", "read failure fresh", "read failure restart"} {
		t.Run(mode, func(t *testing.T) { checkAssistantHandover(t, mode) })
	}
}

func newAssistantHandover(t *testing.T) (*fixture, store.DesignTurn, string) {
	f, _ := newAssistantFixture(t, graph.Task{ID: "t1", Touches: []string{"one"}})
	inboxBlockNeeds(f, "t1", "which?")
	inboxFailRun(f, "t1", "implement", graph.NeedsInput)
	run := inboxMaestro(f, "t1", `{"action":"escalate","reason":"person"}`)
	key := fmt.Sprintf("handover:g1/t1:%d", run)
	chat, err := f.db.AddHandoverChat(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"}, run, key, "T-1 넘김 분석\n처리하고 짧게 보고한다", store.DesignAttachment{Name: "handover.md", Mime: "text/plain", Data: []byte("cause")}, `{"provider":"codex","model":"designer","context_tokens":166667}`, "sandbox", nil, f.clock.Now())
	designOK(t, err)
	turn, err := f.db.HandoverTurn(f.ctx, key)
	designOK(t, err)
	if chat == 0 || turn.ChatID != chat {
		t.Fatal("handover chat was not created", chat, turn)
	}
	checkHandoverRecord(t, f, fmt.Sprintf("handover-chat:%d", chat), 1, "g1", "t1")
	return f, turn, key
}

func checkAssistantHandover(t *testing.T, mode string) {
	f, first, key := newAssistantHandover(t)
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
		checkUnownedHandover(t, f, first, key, judge, calls)
		return
	}
	if strings.HasPrefix(mode, "read failure") {
		checkHandoverReadFailure(t, f, first, mode == "read failure restart", calls)
		return
	}
	f.writeSettings(`{}`)
	var source int64
	if mode == "restart" {
		f.write(".theora/assistant/memory/page.md", "known fact")
		source, _ = interruptAssistant(t, f, first, "closed interrupted", toolCall("read_file", map[string]any{"path": filepath.Join(f.dir, ".theora", "assistant", "memory", "page.md")}))
		checkHandoverRecord(t, f, fmt.Sprintf("handover-told:%d", first.ID), 0, "", "")
		select {
		case call := <-calls:
			t.Fatal("command ran before restart", call)
		default:
		}
		reopenDesignQueue(t, f)
	}
	request := handoverScript(f)
	runHandoverTurn(t, f, first, clock, judge, calls)
	if source != 0 {
		checkAssistantContinuedNotes(t, f, readDesignTurn(t, f, first).RunID, source, true)
		req := awaitSignal(t, f.waitCtx, request)
		requireText(t, req.Items[len(req.Items)-1].Text, designRestartMessage)
	} else {
		awaitSignal(t, f.waitCtx, request)
	}
	if mode == "first and next" {
		second := queueAssistant(t, f, first.ChatID, "고쳐서 보내")
		runHandoverTurn(t, f, second, clock, judge, calls)
		req := awaitSignal(t, f.waitCtx, request)
		if !strings.HasPrefix(req.Items[len(req.Items)-1].Text, "# Turn\n") || designChainAt(t, f, second).Prior != readDesignTurn(t, f, first).RunID {
			t.Fatal("next turn did not carry the first conversation", req.Items)
		}
	}
}

func checkHandoverReadFailure(t *testing.T, f *fixture, turn store.DesignTurn, interrupted bool, calls <-chan handoverCommand) {
	if interrupted {
		f.write(".theora/assistant/memory/page.md", "known fact")
		interruptAssistant(t, f, turn, "closed interrupted", toolCall("read_file", map[string]any{"path": filepath.Join(f.dir, ".theora", "assistant", "memory", "page.md")}))
		reopenDesignQueue(t, f)
	}
	before := f.provider.count("/designer")
	executionSQL(t, f, `ALTER TABLE telegram_messages RENAME TO marker_reads_disabled`)
	handoverScript(f)
	f.tick()
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	if row.Error == "" || row.Answer != "" || f.provider.count("/designer") != before || !strings.Contains(f.log.String(), "no such table: telegram_messages") {
		t.Fatal("owner read error did not stop the turn", row, f.log.String())
	}
	select {
	case call := <-calls:
		t.Fatal("command ran after owner read error", call)
	default:
	}
}

func handoverScript(f *fixture) <-chan codex.Request {
	requests := make(chan codex.Request, 4)
	calls := 0
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		calls++
		if calls%2 == 1 {
			requests <- req
			r := response(toolCall("run", map[string]any{"argv": []string{"theora", "task", "tell", "g1/t1", "fix the cause"}, "cwd": f.dir, "outside": true}))
			r.Provider, r.Model = req.Provider, req.Model
			return r, nil
		}
		r := designAnswer(req, "sent")
		return r, nil
	})
	return requests
}

func runHandoverTurn(t *testing.T, f *fixture, turn store.DesignTurn, clock chatAskClock, judge *assistantReviewJudge, calls <-chan handoverCommand) {
	f.tick()
	job := f.e.designers[turn.ChatID]
	if job == nil {
		t.Fatal("handover job did not start")
	}
	select {
	case <-clock.entered:
		job.cancel()
		finishDesigner(t, f)
		t.Fatal("handover tell requested approval")
	case err := <-job.done:
		job.done <- err
	case <-f.waitCtx.Done():
		t.Fatal("handover did not finish before deadline")
	}
	finishDesigner(t, f)
	checkHandoverCommand(t, f, turn, judge, calls)
}

func checkHandoverCommand(t *testing.T, f *fixture, turn store.DesignTurn, judge *assistantReviewJudge, calls <-chan handoverCommand) {
	row := readDesignTurn(t, f, turn)
	if row.Answer != "sent" || row.Error != "" {
		t.Fatal("handover turn failed", row, f.log.String())
	}
	executable, err := os.Executable()
	designOK(t, err)
	call := awaitSignal(t, f.waitCtx, calls)
	if call.dir != f.dir || !reflect.DeepEqual(call.argv, []string{executable, "task", "tell", "g1/t1", "fix the cause"}) {
		t.Fatal("wrong command execution", call)
	}
	select {
	case extra := <-calls:
		t.Fatal("duplicate command execution", extra)
	default:
	}
	if len(judge.reviews()) != 0 {
		t.Fatal("handover tell was judged", judge.reviews())
	}
	asks, err := f.db.PendingAssistantAsks(f.ctx)
	designOK(t, err)
	if len(asks) != 0 {
		t.Fatal("handover tell made an approval card", asks)
	}
	checkHandoverRecord(t, f, fmt.Sprintf("handover-told:%d", turn.ID), 1, "g1", "t1")
	events, err := f.db.Events(f.ctx, row.RunID)
	designOK(t, err)
	var output bool
	for _, event := range events {
		if event.Kind == agent.ToolResult && strings.Contains(event.Payload, "[exit 0]") {
			output = true
		}
	}
	if !output {
		t.Fatal("successful tell tool result is missing", events)
	}
}

func checkHandoverRecord(t *testing.T, f *fixture, key string, want int, goal, task string) {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer db.Close()
	var count int
	var chat, message int64
	var gotGoal, gotTask string
	err = db.QueryRowContext(f.ctx, `SELECT count(*),COALESCE(max(chat_id),0),COALESCE(max(message_id),0),COALESCE(max(goal_id),''),COALESCE(max(task_id),'') FROM telegram_messages WHERE key=?`, key).Scan(&count, &chat, &message, &gotGoal, &gotTask)
	designOK(t, err)
	if count != want || chat != 0 || message != 0 || gotGoal != goal || gotTask != task {
		t.Fatal("unexpected handover record", key, count, chat, message, gotGoal, gotTask)
	}
}

func checkUnownedHandover(t *testing.T, f *fixture, original store.DesignTurn, key string, judge *assistantReviewJudge, calls <-chan handoverCommand) {
	designOK(t, f.db.DeleteDesignChat(f.ctx, original.ChatID))
	chat, err := f.db.AddDesignChat(f.ctx, "sandbox", nil, f.clock.Now())
	designOK(t, err)
	turn := queueAssistant(t, f, chat, "old handover input")
	executionSQL(t, f, `UPDATE design_turns SET request_id=? WHERE id=?`, key, turn.ID)
	checkHandoverRecord(t, f, fmt.Sprintf("handover-chat:%d", chat), 0, "", "")
	found, err := f.db.HasTelegramMessage(f.ctx, key)
	if err != nil || !found {
		t.Fatal("old creation record is required for this case", found, err)
	}
	request := handoverScript(f)
	for i := 0; i < 2; i++ {
		if i == 1 {
			turn = queueAssistant(t, f, chat, "send the instruction")
		}
		f.tick()
		finishDesigner(t, f)
		req := awaitSignal(t, f.waitCtx, request)
		row := readDesignTurn(t, f, turn)
		if row.Error != "" || row.Answer != "sent" || len(judge.reviews()) != i+1 {
			t.Fatal("unowned tell bypassed judgment", row, judge.reviews())
		}
		if i == 1 && !strings.HasPrefix(req.Items[len(req.Items)-1].Text, "# Turn\n") {
			t.Fatal("unowned next turn did not continue", req.Items)
		}
		checkHandoverRecord(t, f, fmt.Sprintf("handover-told:%d", turn.ID), 0, "", "")
		select {
		case call := <-calls:
			t.Fatal("unowned tell ran", call)
		default:
		}
	}
}
