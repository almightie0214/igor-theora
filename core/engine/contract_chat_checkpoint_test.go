package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestChatCheckpoint(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	t.Run("automatic and queued", checkChatCheckpointAuto)
	t.Run("manual merge reset", checkChatCheckpointManual)
	t.Run("failures", checkChatCheckpointFailures)
	t.Run("compact restart", checkChatCompactRestart)
	t.Run("compacted turn restart", checkChatCompactedTurnRestart)
	t.Run("reset during summary", checkChatCheckpointResetRace)
	t.Run("tried usage", checkChatCheckpointTriedUsage)
}

const chatDelta = `{"decisions":["first decision"],"open_findings":["finding"],"blockers":["blocker"],"remaining_work":["work"],"notes":["first note"]}`

func chatDeltaResponse(text string) codex.Response {
	return response(codex.Item{Kind: "message", Role: "assistant", Text: text})
}

func completeChatInput(t *testing.T, f *fixture, turn store.DesignTurn, answer string) {
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	designOK(t, err)

	designOK(t, f.db.AnswerDesignTurn(f.ctx, turn.ID, run, answer, store.DesignTurnMeta{}, f.clock.Now()))
	designOK(t, f.db.FinishRun(f.ctx, run, "succeeded", "", "{}", f.clock.Now()))
}

func checkChatCheckpointAuto(t *testing.T) { synctest.Test(t, bubblecheckChatCheckpointAuto) }

func bubblecheckChatCheckpointAuto(t *testing.T) {

	f, chat := newDesignChatFixture(t)
	first := queueDesign(t, f, chat, "history user 0")
	queued, err := f.db.AcceptDesignTurn(f.ctx, chat, store.DesignTurnInput{Text: "delayed queued user", Mode: "queue", RequestID: "delayed"}, f.clock.Now())
	designOK(t, err)
	completeChatInput(t, f, first, strings.Repeat("甲", 11000))
	for i := 1; i < 4; i++ {
		turn := queueDesign(t, f, chat, fmt.Sprintf("history user %d", i))
		completeChatInput(t, f, turn, strings.Repeat("乙", 11000))
	}
	current := queueDesign(t, f, chat, "start automatic compaction")
	packets := make(chan string, 3)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if agent.CheckpointRequest(req) {
			requireText(t, req.Items[0].Text, "history user 0", "history user 1", "Theora: ")
			if strings.Contains(req.Items[0].Text, "delayed queued user") || strings.Contains(req.Items[0].Text, "history user 2") {
				t.Error("summary included unselected turns")
			}
			return chatDeltaResponse(chatDelta), nil
		}
		packets <- req.Items[0].Text
		return response(toolCall("reply", map[string]any{"text": "new answer"})), nil
	})
	f.tick()
	finishDesigner(t, f)
	packet := awaitSignal(t, f.waitCtx, packets)
	assertChatCheckpointPacket(t, packet)
	c, turns, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	marked := 0
	for _, turn := range turns {
		if !turn.CompactedAt.IsZero() {
			marked++
		}
	}
	if marked != 2 || c.Checkpoint == "" || readDesignTurn(t, f, current).Answer != "new answer" || !readDesignTurn(t, f, queued.DesignTurn).CompactedAt.IsZero() {
		t.Fatal("wrong checkpoint boundary", marked, c)
	}
	events, err := f.db.Events(f.ctx, readDesignTurn(t, f, current).RunID)
	designOK(t, err)
	assertChatCompactionNote(t, events, 2)
	// The older queued input completes later, and must then join the context.
	f.tick()
	finishDesigner(t, f)
	awaitSignal(t, f.waitCtx, packets)
	queueDesign(t, f, chat, "after delayed completion")
	f.tick()
	finishDesigner(t, f)
	packet = awaitSignal(t, f.waitCtx, packets)
	requireText(t, packet, "delayed queued user", "new answer")
	if !readDesignTurn(t, f, queued.DesignTurn).CompactedAt.IsZero() {
		t.Fatal("queued input was folded before it completed")
	}
}

func assertChatCheckpointPacket(t *testing.T, packet string) {
	requireText(t, packet, "# Checkpoint\n", "## decisions\n- first decision", "history user 2", "history user 3")
	_, conversation, _ := strings.Cut(packet, "# Conversation\n")
	conversation, _, _ = strings.Cut(conversation, "# Draft\n")
	if strings.Contains(conversation, "history user 0") || strings.Contains(conversation, "history user 1") || utf8.RuneCountInString(conversation) > 23000 {
		t.Fatal("history not folded to half")
	}
	if strings.Index(packet, "# Checkpoint\n") > strings.Index(packet, "# Conversation\n") {
		t.Fatal("checkpoint out of order")
	}
}

func assertChatCompactionNote(t *testing.T, events []store.Event, removed int) {
	for _, event := range events {
		var note struct {
			Compaction *struct {
				Chat    int64 `json:"chat"`
				Removed int   `json:"removed_turns"`
				Before  int   `json:"chars_before"`
				After   int   `json:"chars_after"`
			} `json:"compaction"`
		}
		if event.Kind == agent.Note && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Compaction != nil {
			if n := note.Compaction; n.Chat <= 0 || n.Removed != removed || n.After >= n.Before {
				t.Fatal(event)
			}
			return
		}
	}
	t.Fatal("missing compaction note")
}

func checkChatCheckpointManual(t *testing.T) { synctest.Test(t, bubblecheckChatCheckpointManual) }

func bubblecheckChatCheckpointManual(t *testing.T) {

	f, chat := newDesignChatFixture(t)
	first := queueDesign(t, f, chat, "exposed input")
	completeChatInput(t, f, first, strings.Repeat("答", 500))
	// Completed history has no pending turn for SaveDesignTurnDraft.
	executionSQL(t, f, `INSERT INTO design_drafts(chat_id,id,seq,title,revision,body,updated_at) VALUES(?,'D-1',1,'keep',1,?,?)`, chat, `{"title":"keep","spec":"checkpoint draft","design":"keep draft","tasks":[{"title":"keep task","spec":"keep spec","touches":["core/keep.go"]}]}`, f.clock.Now().UTC().Format(time.RFC3339))
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if !agent.CheckpointRequest(req) {
			t.Error("manual compaction ran tools")
		}
		if n == 0 {
			requireText(t, req.Items[0].Text, "Theora: ")
			return chatDeltaResponse(chatDelta), nil
		}
		requireText(t, req.Items[0].Text, "first decision", "blocker", "work", "finding", "first note")
		return chatDeltaResponse(`{"decisions":["second decision"],"open_findings":null,"blockers":null,"remaining_work":null,"notes":["second note"]}`), nil
	})
	for i := 0; i < 2; i++ {
		if i > 0 {
			turn := queueDesign(t, f, chat, "more material")
			completeChatInput(t, f, turn, strings.Repeat("新", 500))
		}
		id, err := f.db.RequestDesignCompact(f.ctx, chat, f.clock.Now())
		designOK(t, err)
		f.tick()
		finishDesigner(t, f)
		row := readDesignTurn(t, f, store.DesignTurn{ID: id, ChatID: chat})
		if row.Kind != "compact" || row.Answer != fmt.Sprintf("압축했습니다 (%d턴)", i+1) || row.Error != "" {
			t.Fatal(row)
		}
		_, turns, err := f.db.DesignChat(f.ctx, chat)
		designOK(t, err)

		for _, turn := range turns {
			if turn.ID != id && turn.CompactedAt.IsZero() {
				t.Fatal("manual compact left a completed turn", turn.ID)
			}
		}
	}
	c, _, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	requireText(t, c.Checkpoint, "first decision", "second decision", "finding", "blocker", "work", "first note", "second note")
	checkChatContextReset(t, f, chat)
}

func checkChatContextReset(t *testing.T, f *fixture, chat int64) {
	pending := queueDesign(t, f, chat, "pending stays")
	designOK(t, f.db.ResetDesignChat(f.ctx, chat, f.clock.Now()))
	c, turns, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	if c.Checkpoint != "" || len(turns) != 5 {
		t.Fatal("reset deleted history or retained checkpoint", c, len(turns))
	}
	for _, turn := range turns {
		if (turn.ID == pending.ID) != turn.CompactedAt.IsZero() {
			t.Fatal("reset marked the wrong turn", turn)
		}
	}
	drafts, err := f.db.DesignDrafts(f.ctx, chat)
	designOK(t, err)
	if len(drafts) != 1 || !strings.Contains(string(drafts[0].Body), "keep draft") {
		t.Fatal(drafts)
	}
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if strings.Contains(req.Items[0].Text, "# Checkpoint") {
			t.Error("reset context leaked")
		}
		return response(toolCall("reply", map[string]any{"text": "reset answer"})), nil
	})
	f.tick()
	finishDesigner(t, f)
	if readDesignTurn(t, f, pending).Answer != "reset answer" {
		t.Fatal("pending input lost during reset")
	}

}

func checkChatCheckpointFailures(t *testing.T) {
	for _, name := range []string{"provider", "invalid json", "no reduction"} {
		t.Run(name, fixtureBubble(func(t *testing.T) {

			f, chat := newDesignChatFixture(t)
			for i := 0; i < 2; i++ {
				turn := queueDesign(t, f, chat, fmt.Sprintf("long input %d", i))
				completeChatInput(t, f, turn, strings.Repeat("長", 21000))
			}
			turn := queueDesign(t, f, chat, "continue after failure")
			f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				if agent.CheckpointRequest(req) {
					switch name {
					case "provider":
						return codex.Response{}, errors.New("summary unavailable")
					case "invalid json":
						return chatDeltaResponse(`{"decisions":12}`), nil
					default:
						return chatDeltaResponse(`{"notes":["` + strings.Repeat("大", 45000) + `"]}`), nil
					}
				}
				requireText(t, req.Items[0].Text, "long input 0", "long input 1")
				return response(toolCall("reply", map[string]any{"text": "still answered"})), nil
			})
			f.tick()
			finishDesigner(t, f)
			row := readDesignTurn(t, f, turn)
			c, turns, err := f.db.DesignChat(f.ctx, chat)
			designOK(t, err)
			if row.Answer != "still answered" || c.Checkpoint != "" || f.provider.count("/designer") != 2 {
				t.Fatal(row, c)
			}
			for _, turn := range turns {
				if !turn.CompactedAt.IsZero() {
					t.Fatal("failed summary marked history")
				}
			}
			events, err := f.db.Events(f.ctx, row.RunID)
			designOK(t, err)
			found := false
			for _, event := range events {
				found = found || (event.Kind == agent.Note && strings.Contains(event.Payload, `"compaction_failed"`))
			}
			if !found {
				t.Fatal("missing compaction_failed note")
			}
		}))
	}
}

func checkChatCheckpointTriedUsage(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(fmt.Sprintf("failed=%t", failed), fixtureBubble(func(t *testing.T) {

			f, chat := newDesignChatFixture(t)
			f.e = New(f.deps)
			for i := 0; i < 2; i++ {
				turn := queueDesign(t, f, chat, fmt.Sprintf("long input %d", i))
				completeChatInput(t, f, turn, strings.Repeat("長", 21000))
			}
			turn := queueDesign(t, f, chat, "answer after a long checkpoint")
			tried := codex.Usage{Input: 13, CachedInput: 3, Output: 90, Known: codex.UsageKnown{Input: true, CachedInput: true, Output: true}}
			mainOutput := 125
			if failed {
				tried.Output = 110
			}
			f.provider.set("/designer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
				if agent.CheckpointRequest(req) {
					requireNoDeadline(t, f.clock, ctx, "design checkpoint request")
					r := chatDeltaResponse(chatDelta)
					r.Usage.Output = 1000001
					r.Tried = []codex.Tried{{Provider: "codex", Model: "prior", Account: "first", ErrorCode: "unavailable", Usage: tried}}
					if failed {
						return r, errors.New("summary unavailable after a charged attempt")
					}
					return r, nil
				}
				r := response(toolCall("reply", map[string]any{"text": "answered after checkpoint"}))
				r.Usage.Output = mainOutput
				return r, nil
			})
			f.tick()
			finishDesigner(t, f)
			row := readDesignTurn(t, f, turn)
			run, err := f.db.LastRun(f.ctx, designRef(), "design")
			designOK(t, err)
			want := store.Usage{Input: tried.Input + 5, CachedInput: tried.CachedInput + 2, Output: tried.Output + mainOutput}
			if !failed {
				want.Input += 5
				want.CachedInput += 2
				want.Output += 1000001
			}
			if row.Answer != "answered after checkpoint" || row.Error != "" || run.Status != "succeeded" || runUsage(t, f, run.ID) != want {
				t.Fatal("long checkpoint prevented progress or usage was not recorded", row, run, want)
			}
			c, _, err := f.db.DesignChat(f.ctx, chat)
			designOK(t, err)
			if (c.Checkpoint == "") != failed {
				t.Fatal("wrong summary outcome", c.Checkpoint)
			}
		}))
	}
}

func checkChatCheckpointResetRace(t *testing.T) { synctest.Test(t, bubblecheckChatCheckpointResetRace) }

func bubblecheckChatCheckpointResetRace(t *testing.T) {

	f, chat := newDesignChatFixture(t)
	first := queueDesign(t, f, chat, "material before reset")
	completeChatInput(t, f, first, strings.Repeat("文", 500))
	id, err := f.db.RequestDesignCompact(f.ctx, chat, f.clock.Now())
	designOK(t, err)
	f.provider.set("/designer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		designOK(t, f.db.ResetDesignChat(ctx, chat, f.clock.Now()))
		return chatDeltaResponse(chatDelta), nil
	})
	f.tick()
	finishDesigner(t, f)
	c, turns, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	row := readDesignTurn(t, f, store.DesignTurn{ID: id, ChatID: chat})
	if c.Checkpoint != "" || turns[0].CompactedAt.IsZero() || row.Answer != "압축하지 못했습니다." {
		t.Fatal("late checkpoint undid reset", c, row)
	}
	events, err := f.db.Events(f.ctx, row.RunID)
	designOK(t, err)
	found := false
	for _, event := range events {
		found = found || (event.Kind == agent.Note && strings.Contains(event.Payload, `"compaction_failed"`))
	}
	if !found {
		t.Fatal("missing compaction_failed note for stale summary")
	}
}

func checkChatCompactedTurnRestart(t *testing.T) {
	synctest.Test(t, bubblecheckChatCompactedTurnRestart)
}

func bubblecheckChatCompactedTurnRestart(t *testing.T) {
	f, chat := newDesignChatFixture(t)
	for i := 0; i < 2; i++ {
		turn := queueDesign(t, f, chat, fmt.Sprintf("history %d", i))
		completeChatInput(t, f, turn, strings.Repeat("長", 21000))
	}
	path := "continue.md"
	f.write("continue.md", "recorded tool result after automatic compaction")
	turn := queueDesign(t, f, chat, "continue after automatic compaction")
	requests := make(chan codex.Request, 3)
	entered := make(chan struct{})
	f.provider.set("/designer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		requests <- req
		if agent.CheckpointRequest(req) {
			return response(codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","summary":[{"type":"summary_text","text":"summary reasoning"}]}`)}, codex.Item{Kind: "message", Role: "assistant", Text: chatDelta}), nil
		}
		if n == 1 {
			return response(codex.Item{Kind: "message", Role: "assistant", Text: "loop reasoning"}, codex.Item{Kind: "message", Role: "assistant", Text: "read the saved material"}, toolCall("read_file", map[string]any{"path": path})), nil
		}
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	job := f.e.chat.designers[chat]
	select {
	case <-entered:
	case err := <-job.done:
		job.done <- err
		t.Fatalf("design ended before second main request: %v; logs=%s", err, f.log.String())
	case <-f.waitCtx.Done():
		t.Fatal("second main request did not arrive before test deadline")
	}
	firstRun := job.runID
	job.cancel()
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	if row.RunID != firstRun || row.Answer != "" || row.Error != "" {
		t.Fatal("interrupted compacted turn was closed", row)
	}
	events, err := f.db.Events(f.ctx, firstRun)
	designOK(t, err)
	assertChatCompactionNote(t, events, 1)
	assembled, err := RunRequests(events)
	designOK(t, err)
	if len(assembled) != 3 {
		t.Fatal("summary and both main requests must be recorded", len(assembled))
	}
	for i, recorded := range assembled {
		actual := awaitSignal(t, f.waitCtx, requests)
		if briefJSON(recorded) != briefJSON(actual) {
			t.Fatalf("request %d differs from provider input: got %s want %s", i, briefJSON(recorded), briefJSON(actual))
		}
	}
	finishChatCompactedTurn(t, f, turn, firstRun)
}

func finishChatCompactedTurn(t *testing.T, f *fixture, turn store.DesignTurn, firstRun int64) {
	reopenDesignQueue(t, f)
	continued := make(chan codex.Request, 1)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		continued <- req
		return response(toolCall("reply", map[string]any{"text": "continued compacted turn"})), nil
	})
	f.tick()
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	if row.Error != "" || row.Answer != "continued compacted turn" || row.RunID == firstRun {
		t.Fatal("compacted turn did not continue", row)
	}
	req := awaitSignal(t, f.waitCtx, continued)
	requireText(t, requestText(req), "# Restart", "loop reasoning", "read the saved material")
	found := false
	for _, item := range req.Items {
		if item.Kind == "function_call_output" && item.CallID == "read_file" && strings.Contains(item.Output, "recorded tool result after automatic compaction") {
			found = true
		}
	}
	if !found {
		t.Fatal("continued request lost recorded tool output", req.Items)
	}
	events, err := f.db.Events(f.ctx, row.RunID)
	designOK(t, err)
	run, err := f.db.LastRun(f.ctx, designRef(), "design")
	designOK(t, err)
	if run.Status != "succeeded" || run.ID != row.RunID || continuedNote(events) != firstRun {
		t.Fatal("continuation did not finish the linked run", run, events)
	}
}

func checkChatCompactRestart(t *testing.T) { synctest.Test(t, bubblecheckChatCompactRestart) }

func bubblecheckChatCompactRestart(t *testing.T) {

	f, chat := newDesignChatFixture(t)
	first := queueDesign(t, f, chat, "material")
	completeChatInput(t, f, first, strings.Repeat("文", 500))
	id, err := f.db.RequestDesignCompact(f.ctx, chat, f.clock.Now())
	designOK(t, err)
	turn := store.DesignTurn{ID: id, ChatID: chat}
	openDesignChatRun(t, f, turn)
	f.provider.set("/designer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return chatDeltaResponse(chatDelta), nil
	})
	f.tick()
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	if row.Error != "" || row.Answer != "압축했습니다 (1턴)" {
		t.Fatal("compact turn was not restarted", row)
	}
}
