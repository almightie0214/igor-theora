package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestDesignTurns(t *testing.T) {
	t.Run("StoreDesignTurnsLifecycle", checkStoreDesignTurnsLifecycle)
	t.Run("StoreDesignTurnAtomic", checkStoreDesignTurnAtomic)
	t.Run("StoreDesignTurnUsage", checkStoreDesignTurnUsage)
	t.Run("turn run replacement links", checkTurnRunReplacementLinks)
	t.Run("bounded read statements", checkDesignTurnReadStatements)
	t.Run("StoreDesignChatSnapshot", checkStoreDesignChatSnapshot)
	t.Run("StoreDesignChatSnapshotErrors", checkStoreDesignChatSnapshotErrors)
	t.Run("StoreDesignAttachments", checkStoreDesignAttachments)
	t.Run("StoreDesignAttachmentAtomic", checkStoreDesignAttachmentAtomic)
	t.Run("StoreDesignTurnStop", checkStoreDesignTurnStop)
	t.Run("reserved request prefixes", checkReservedDesignRequests)
	t.Run("reserved choice and lookup", checkReservedDesignChoice)
}

func checkTurnRunReplacementLinks(t *testing.T) {
	for _, kind := range []string{"", "review", "compact"} {
		t.Run("kind="+kind, func(t *testing.T) {
			s := newStore(t)
			ctx, at := t.Context(), designAt()
			chat, turn := newDesignChat(t, s, "question", at)
			_, err := s.db.Exec(`UPDATE design_turns SET kind=? WHERE id=?`, kind, turn)
			designError(t, err, nil)
			var prior int64
			for version := int64(0); version < 3; version++ {
				run := fieldRun(t, s, designRunStage(kind), "", true)
				claimed, err := s.ClaimDesignQueue(ctx, chat, turn, version, run, at)
				designError(t, err, nil)
				if claimed.RunID != run {
					t.Fatal(claimed)
				}
				got := seqRows(t, s, fmt.Sprintf(`SELECT json_extract(payload,'$.turn_prior_run') FROM events WHERE run_id=%d AND kind='note' AND json_type(payload,'$.turn_prior_run') IS NOT NULL`, run))
				want := ""
				if prior != 0 {
					want = fmt.Sprint(prior)
				}
				if got != want {
					t.Fatalf("version %d link=%q want=%q", version, got, want)
				}
				designError(t, s.FinishRun(ctx, run, "interrupted", "interrupted", "null", at), nil)
				prior = run
			}
			_, err = s.db.Exec(`CREATE TRIGGER reject_turn_link BEFORE INSERT ON events WHEN json_type(NEW.payload,'$.turn_prior_run') IS NOT NULL BEGIN SELECT RAISE(ABORT,'link write failed'); END`)
			designError(t, err, nil)
			run := fieldRun(t, s, designRunStage(kind), "", true)
			if _, err := s.ClaimDesignQueue(ctx, chat, turn, 3, run, at); err == nil || !strings.Contains(err.Error(), "link write failed") {
				t.Fatal("link failure hidden", err)
			}
			d, err := s.DesignDeliveries(ctx, chat)
			designError(t, err, nil)
			if len(d) != 1 || d[0].RunID != prior || d[0].EditVersion != 3 {
				t.Fatal("failed claim changed turn", d)
			}
		})
	}
}

func checkDesignTurnReadStatements(t *testing.T) {
	for _, count := range []int{0, 1, 7} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			s, path := newExecutionStore(t)
			ctx := t.Context()
			chat, want := seedDesignReadTurns(t, s, count)
			statements := wrapWriterWait(t, s, path, nil, nil)
			wantStatements := 1
			if count > 0 {
				wantStatements = 2
			}
			*statements = 0
			got, err := s.DesignDeliveries(ctx, chat)
			designError(t, err, nil)
			if *statements != wantStatements || !reflect.DeepEqual(got, want) {
				t.Fatalf("deliveries: statements=%d want=%d; got=%+v want=%+v", *statements, wantStatements, got, want)
			}
			*statements = 0
			_, snapshot, err := s.DesignChatSnapshot(ctx, chat)
			designError(t, err, nil)
			if *statements != wantStatements+1 || !reflect.DeepEqual(snapshot, want) {
				t.Fatalf("snapshot: statements=%d turns=%+v", *statements, snapshot)
			}
			*statements = 0
			_, turns, err := s.DesignChat(ctx, chat)
			designError(t, err, nil)
			if *statements != wantStatements+1 || len(turns) != count {
				t.Fatalf("chat: statements=%d turns=%+v", *statements, turns)
			}
			for i := range turns {
				if !reflect.DeepEqual(turns[i], want[i].DesignTurn) {
					t.Fatalf("turn %d: got=%+v want=%+v", i, turns[i], want[i].DesignTurn)
				}
			}
			_, err = s.db.Exec(`DROP TABLE design_attachments`)
			designError(t, err, nil)
			if count > 0 {
				_, err = s.DesignDeliveries(ctx, chat)
				if err == nil || !strings.Contains(err.Error(), "design_attachments") {
					t.Fatalf("attachment read failure hidden: %v", err)
				}
			}
		})
	}
}

func seedDesignReadTurns(t *testing.T, s *Store, count int) (int64, []DesignDelivery) {
	ctx, at := t.Context(), designAt()
	chat, err := s.AddDesignChat(ctx, "sandbox", nil, at)
	designError(t, err, nil)
	_, err = s.AcceptDesignTurn(ctx, 0, DesignTurnInput{Text: "other chat", Attachments: []DesignAttachment{{Name: "outside.txt", Mime: "text/plain"}}}, at)
	designError(t, err, nil)
	var want []DesignDelivery
	for i := range count {
		input := DesignTurnInput{Text: fmt.Sprint(i), RequestID: fmt.Sprintf("bounded-%d", i), Mode: "queue", AcceptsChoices: i%2 == 0}
		if i%2 == 0 {
			input.Attachments = []DesignAttachment{{Name: "one.txt", Mime: "text/plain", Data: []byte("one")}, {Name: "two.txt", Mime: "text/plain", Data: []byte("two")}}
		}
		d, err := s.AcceptDesignTurn(ctx, chat, input, at)
		designError(t, err, nil)
		wantDelivery := "queued"
		if i == 0 {
			wantDelivery = "ready"
		}
		if d.Delivery != wantDelivery || d.RequestID != input.RequestID || d.AcceptsChoices != input.AcceptsChoices || len(d.Attachments) != len(input.Attachments) {
			t.Fatalf("turn %d lost delivery or attachments: %+v", i, d)
		}
		for j, a := range d.Attachments {
			wantInfo := DesignAttachmentInfo{ID: a.ID, Name: input.Attachments[j].Name, Mime: "text/plain", Size: 3}
			if a.ID <= 0 || a != wantInfo {
				t.Fatal("attachment metadata/order changed", d)
			}
		}
		d.EditVersion = int64(i + 1)
		if i > 0 {
			previous, source := want[i-1].ID, want[0].ID
			d.PreviousTurnID, d.SourceTurnID = &previous, &source
		}
		_, err = s.db.ExecContext(ctx, `UPDATE design_turns SET edit_version=?,previous_turn_id=?,source_turn_id=? WHERE id=?`, d.EditVersion, d.PreviousTurnID, d.SourceTurnID, d.ID)
		designError(t, err, nil)
		want = append(want, d)
	}
	return chat, want
}

func checkReservedDesignRequests(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	for _, id := range []string{"handover:g/t:1", "forward:project:1:2:target", "newchat:1:2", "carried:1:2"} {
		input := DesignTurnInput{Text: "forged", RequestID: id}
		if _, err := s.AcceptDesignTurn(ctx, 0, input, at); err == nil {
			t.Fatal("reserved request accepted", id)
		}
		queueCounts(t, s, 0, 0, 0)
		seed := input
		seed.RequestID = "seed:" + id
		turn, err := s.AcceptDesignTurn(ctx, 0, seed, at)
		designError(t, err, nil)
		_, err = s.db.ExecContext(ctx, `UPDATE design_turns SET request_id=? WHERE id=?`, id, turn.ID)
		designError(t, err, nil)
		before, err := s.DesignDeliveries(ctx, turn.ChatID)
		designError(t, err, nil)
		if _, err := s.AcceptDesignTurn(ctx, 0, input, at); err == nil || !strings.Contains(err.Error(), "reserved design request_id prefix") {
			t.Fatalf("existing reserved request %q was not rejected: %v", id, err)
		}
		after, err := s.DesignDeliveries(ctx, turn.ChatID)
		designError(t, err, nil)
		if !reflect.DeepEqual(before, after) {
			t.Fatal("rejected request changed existing turn", before, after)
		}
		designError(t, s.DeleteDesignChat(ctx, turn.ChatID), nil)
	}
	queueCounts(t, s, 0, 0, 0)
}

func checkReservedDesignChoice(t *testing.T) {
	for _, id := range []string{"newchat:1:2", "carried:1:2"} {
		for _, choice := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s choice=%t", id, choice), func(t *testing.T) {
				checkReservedDesignPrior(t, id, choice)
			})
		}
	}
}

func checkReservedDesignPrior(t *testing.T, id string, choice bool) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	input := DesignTurnInput{Text: "same input", RequestID: "ordinary"}
	var source, chat int64
	var answers []DesignAnswer
	var prior DesignDelivery
	var hash string
	var err error
	if choice {
		d, _, run := choiceSource(t, s)
		publishChoice(t, s, d, run)
		chat, source = d.ChatID, d.ID
		answers = []DesignAnswer{{OptionID: "a"}, {OptionID: "b"}}
		hash, err = designChoiceHash(chat, source, answers, input)
		designError(t, err, nil)
		prior, err = s.AnswerDesignChoice(ctx, chat, source, answers, input, at)
	} else {
		hash, err = designRequestHash(0, input)
		designError(t, err, nil)
		prior, err = s.AcceptDesignTurn(ctx, 0, input, at)
	}
	designError(t, err, nil)
	_, err = s.db.ExecContext(ctx, `UPDATE design_turns SET request_id=? WHERE id=?`, id, prior.ID)
	designError(t, err, nil)
	before, err := s.DesignDeliveries(ctx, prior.ChatID)
	designError(t, err, nil)
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	designError(t, err, nil)
	matched, err := designRequestTurn(ctx, tx, id, hash)
	designError(t, err, nil)
	designError(t, tx.Commit(), nil)
	if matched.ID != prior.ID {
		t.Fatal("fixture cannot return prior request", matched, prior)
	}
	input.RequestID = id
	if _, err = s.FindDesignRequest(ctx, chat, source, answers, input); err == nil || !strings.Contains(err.Error(), "reserved design request_id prefix") {
		t.Fatalf("lookup %s: %v", id, err)
	}
	if choice {
		if _, err = s.AnswerDesignChoice(ctx, chat, source, answers, input, at); err == nil || !strings.Contains(err.Error(), "reserved design request_id prefix") {
			t.Fatalf("choice %s: %v", id, err)
		}
	}
	after, err := s.DesignDeliveries(ctx, prior.ChatID)
	designError(t, err, nil)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("reserved retry changed input", before, after)
	}
}

func checkStoreDesignTurnsLifecycle(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	text := strings.Repeat("설", 65) + "\nsecond line"
	chat, first := newDesignChat(t, s, text, at)
	other, second := newDesignChat(t, s, "other", at.Add(-24*time.Hour))
	t.Run("admission", func(t *testing.T) {
		c, turns := readDesignChat(t, s, chat)
		if c.Title != strings.Repeat("설", 60) || !c.Pending || len(turns) != 1 || turns[0].Text != text || turns[0].Notice != "" || turns[0].Complete() || !turns[0].CreatedAt.Equal(at) {
			t.Fatal(c, turns)
		}
		_, _, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "again"}, at)
		designError(t, err, ErrDesignTurnPending)
		pending, err := s.PendingDesignTurns(ctx)
		designError(t, err, nil)
		if len(pending) == 0 || pending[0].ID != first {
			t.Fatal(pending)
		}
	})
	t.Run("answer", func(t *testing.T) {
		if err := s.AnswerDesignTurn(ctx, first, 17, " \n ", DesignTurnMeta{}, at); err == nil {
			t.Fatal("empty answer accepted")
		}
		designError(t, s.AnswerDesignTurn(ctx, first, 17, "answer", DesignTurnMeta{Notice: "engine notice"}, at), nil)
		designError(t, s.FailDesignTurn(ctx, first, 99, "late failure", DesignTurnMeta{}), nil)
		if err := s.AnswerDesignTurn(ctx, first, 99, "replacement", DesignTurnMeta{}, at); err == nil {
			t.Fatal("answered turn replaced")
		}
		c, turns := readDesignChat(t, s, chat)
		want := DesignTurn{ID: first, ChatID: chat, Text: text, CreatedAt: at, RunID: 17, Answer: "answer", Notice: "engine notice", AnsweredAt: at, Unread: true}
		if c.Pending || !reflect.DeepEqual(turns, []DesignTurn{want}) || want.DisplayAnswer() != "answer\n\nengine notice" || !want.Complete() {
			t.Fatal(c, turns)
		}
	})
	t.Run("failure", func(t *testing.T) {
		for _, line := range []string{"", " ", "two\nlines", "two\rlines"} {
			if err := s.FailDesignTurn(ctx, second, 18, line, DesignTurnMeta{}); err == nil {
				t.Fatalf("accepted error %q", line)
			}
		}
		designError(t, s.FailDesignTurn(ctx, second, 18, "failed", DesignTurnMeta{}), nil)
		c, turns := readDesignChat(t, s, other)
		if c.Pending || turns[0].RunID != 18 || turns[0].Error != "failed" {
			t.Fatal(c, turns)
		}
		p, err := s.PendingDesignTurns(ctx)
		designError(t, err, nil)
		if len(p) != 0 {
			t.Fatal(p)
		}
	})
	t.Run("new turns after completion", func(t *testing.T) {
		_, third, err := s.AddDesignTurn(ctx, other, DesignTurnInput{Text: "next"}, at)
		designError(t, err, nil)
		_, _, err = s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "next"}, at)
		designError(t, err, nil)
		p, err := s.PendingDesignTurns(ctx)
		designError(t, err, nil)
		if len(p) == 0 || p[0].ID != third {
			t.Fatal(p)
		}
		designError(t, s.AnswerDesignTurn(ctx, third, 0, "", DesignTurnMeta{Notice: DesignSteeredText}, at), nil)
		_, rows := readDesignChat(t, s, other)
		if row := rows[1]; row.Answer != "" || row.Notice != DesignSteeredText || !row.Complete() || row.DisplayAnswer() != DesignSteeredText {
			t.Fatal(row)
		}
	})
	t.Run("text limits", func(t *testing.T) {
		for _, invalid := range []string{"", " \t\n", strings.Repeat("a", 32769), strings.Repeat("설", 10923)} {
			if _, _, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: invalid}, at); err == nil {
				t.Fatalf("accepted %d bytes", len(invalid))
			}
		}
		chats, err := s.DesignChats(ctx)
		designError(t, err, nil)
		if len(chats) != 2 {
			t.Fatal(chats)
		}
		boundary, _ := newDesignChat(t, s, strings.Repeat("x", 32768), at)
		if c, _ := readDesignChat(t, s, boundary); len(c.Title) != 60 {
			t.Fatal(c)
		}
		short, _ := newDesignChat(t, s, "first line\nsecond line", at)
		if c, _ := readDesignChat(t, s, short); c.Title != "first line" {
			t.Fatal(c)
		}
	})
}

func checkStoreDesignChatSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.sqlite3")
	writer, err := Open(path)
	designError(t, err, nil)
	defer writer.Close()
	ctx, at := context.Background(), designAt()
	d, queued, run := choiceSource(t, writer)
	designError(t, writer.AnswerDesignTurn(ctx, d.ID, run, "answer", DesignTurnMeta{}, at), nil)
	designError(t, writer.FinishRun(ctx, run, "succeeded", "", "null", at), nil)
	nextRun := fieldRun(t, writer, "design", "", true)
	claimed, err := writer.ClaimDesignQueue(ctx, d.ChatID, queued.ID, queued.EditVersion, nextRun, at)
	designError(t, err, nil)
	designError(t, writer.CompactDesignChat(ctx, d.ChatID, "checkpoint", nil, true, 0, at), nil)
	wantChat, _ := readDesignChat(t, writer, d.ChatID)
	wantTurns, err := writer.DesignDeliveries(ctx, d.ChatID)
	designError(t, err, nil)
	if len(wantTurns) != 2 || !reflect.DeepEqual(wantTurns[1], claimed) || claimed.PreviousTurnID == nil || *claimed.PreviousTurnID != d.ID {
		t.Fatal("snapshot fixture lacks claimed predecessor", wantTurns)
	}
	reader, err := OpenReadOnly(path)
	designError(t, err, nil)
	defer reader.Close()
	reset := false
	wrapGoalCardRead(t, reader, path, "SELECT t.id,t.chat_id", func() {
		designError(t, writer.ResetDesignChat(ctx, d.ChatID, at.Add(time.Minute)), nil)
		reset = true
	})
	chat, turns, err := reader.DesignChatSnapshot(ctx, d.ChatID)
	designError(t, err, nil)
	if !reset || !reflect.DeepEqual(chat, wantChat) || !reflect.DeepEqual(turns, wantTurns) {
		t.Fatalf("mixed snapshot: reset=%t chat=%+v turns=%+v; want %+v %+v", reset, chat, turns, wantChat, wantTurns)
	}
	chat, turns, err = reader.DesignChatSnapshot(ctx, d.ChatID)
	designError(t, err, nil)
	if chat.Checkpoint != "" || chat.CheckpointTainted || turns[0].CompactedAt.IsZero() || !turns[1].CompactedAt.IsZero() {
		t.Fatal("next snapshot did not observe reset", chat, turns)
	}
}

func checkStoreDesignChatSnapshotErrors(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	empty, err := s.AddDesignChat(ctx, "sandbox", nil, designAt())
	designError(t, err, nil)
	chat, turns, err := s.DesignChatSnapshot(ctx, empty)
	designError(t, err, nil)
	if chat.ID != empty || len(turns) != 0 {
		t.Fatal(chat, turns)
	}
	_, _, err = s.DesignChatSnapshot(ctx, empty+100)
	designError(t, err, sql.ErrNoRows)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, _, err = s.DesignChatSnapshot(canceled, empty)
	designError(t, err, context.Canceled)
	id, _ := newDesignChat(t, s, "turn", designAt())
	_, err = s.db.Exec(`ALTER TABLE design_turns RENAME COLUMN edit_version TO unavailable_version`)
	designError(t, err, nil)
	if _, _, err = s.DesignChatSnapshot(ctx, id); err == nil || !strings.Contains(err.Error(), "edit_version") {
		t.Fatalf("delivery SQL failure hidden: %v", err)
	}
}

func checkStoreDesignTurnUsage(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, turn := newDesignChat(t, s, "question", at)
	run := fieldRun(t, s, "design", "", true)
	designError(t, s.seedDesignRun(ctx, turn, run), nil)
	recordUsage(t, s, run, Usage{Input: 10, CachedInput: 4, Output: 2}, at)
	designError(t, s.AppendEvent(ctx, run, "model_response", `{"Provider":"claude","Model":"answer","Usage":{"Input":7,"CachedInput":2,"Output":4,"Known":{"Input":true,"CachedInput":true,"Output":true}},"Tried":[{"Provider":"codex","Model":"tried","Usage":{"Input":3,"CachedInput":1,"Output":1,"Known":{"Input":true,"CachedInput":true,"Output":true}}}]}`, at), nil)
	designError(t, s.AppendEvent(ctx, run, "model_response", `{"Provider":"claude","Model":"refresh","Refresh":true,"Usage":{"Input":5,"CachedInput":3,"Output":0,"Known":{"Input":true,"CachedInput":true,"Output":true}}}`, at), nil)
	designError(t, s.AddJudgeCall(ctx, JudgeCall{At: at, RunID: run, Purpose: "assistant_review", GoalID: DesignGoal, TaskID: DesignTask, Input: new(int64(100)), Output: new(int64(100))}), nil)
	other := fieldRun(t, s, "design", "", true)
	for range 128 {
		recordUsage(t, s, other, Usage{Input: 100, CachedInput: 50, Output: 100}, at)
	}
	_, err := s.db.Exec("ANALYZE")
	designError(t, err, nil)
	designError(t, s.SetDesignRunResult(ctx, run, map[string]string{"answer": "saved"}), nil)
	for _, finish := range []bool{false, true} {
		if finish {
			designError(t, s.AnswerDesignTurn(ctx, turn, run, "answer", DesignTurnMeta{}, at), nil)
			designError(t, s.FinishRun(ctx, run, "succeeded", "", `{"answer":"saved"}`, at), nil)
		}
		got, err := s.DesignTurn(ctx, turn)
		designError(t, err, nil)
		if got.Uncached != 15 || got.Cached != 10 || got.Output != 7 {
			t.Fatalf("design turn usage: %+v", got)
		}
		stored, err := s.Runs(ctx, graph.TaskRef{GoalID: DesignGoal, ID: DesignTask}, nil)
		designError(t, err, nil)
		if stored[0].Result != `{"answer":"saved"}` || finish && stored[0].Model != "claude/answer" {
			t.Fatal("saved result or answering model changed", stored[0])
		}
	}
	for _, target := range []struct {
		where string
		id    int64
	}{{"t.id=?", turn}, {"t.chat_id=? ORDER BY t.id", chat}} {
		q := &designTurnQuery{DB: s.db}
		_, err := designTurns(t.Context(), q, target.where, target.id)
		designError(t, err, nil)
		plan := humanQuestionPlan(t, s.db, q.query, q.args...)
		if !strings.Contains(plan, "usage_run (run_id=?)") || strings.Contains(plan, "SCAN usage") {
			t.Fatal("turn lookup must only aggregate its run's usage", plan)
		}
		t.Log(target.where, plan)
	}
}

type designTurnQuery struct {
	*sql.DB
	query string
	args  []any
}

func (q *designTurnQuery) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if q.query == "" {
		q.query, q.args = query, args
	}
	return q.DB.QueryContext(ctx, query, args...)
}

func checkStoreDesignTurnAtomic(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	_, err := s.db.Exec(`CREATE TRIGGER reject_design_turn BEFORE INSERT ON design_turns BEGIN SELECT RAISE(ABORT,'turn write failed'); END`)
	designError(t, err, nil)
	if _, _, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: "question"}, designAt()); err == nil {
		t.Fatal("injected turn write failure was ignored")
	}
	chats, err := s.DesignChats(ctx)
	designError(t, err, nil)
	if len(chats) != 0 {
		t.Fatal("failed first turn left a chat", chats)
	}
	_, err = s.db.Exec(`DROP TRIGGER reject_design_turn`)
	designError(t, err, nil)
	chat, _ := newDesignChat(t, s, "question", designAt())
	c, turns := readDesignChat(t, s, chat)
	if !c.Pending || len(turns) != 1 {
		t.Fatal(c, turns)
	}
}

func checkStoreDesignAttachments(t *testing.T) {
	t.Parallel()
	t.Run("image inputs", checkDesignImageInputs)
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	input := DesignTurnInput{Text: "files", Model: `{"provider":"codex","model":"test","effort":"high","context_tokens":200000}`, Attachments: []DesignAttachment{
		{Name: "notes.md", Mime: "text/plain", Data: []byte("설계\ntext"), Size: 999},
		{Name: "picture.png", Mime: "image/png", Data: designPNG(t, 2, 3)},
	}}
	chat, first, err := s.AddDesignTurn(ctx, 0, input, at)
	designError(t, err, nil)
	t.Run("pending input", func(t *testing.T) {
		pending, err := s.PendingDesignTurns(ctx)
		designError(t, err, nil)
		if len(pending) == 0 || pending[0].ID != first || pending[0].Model != input.Model || len(pending[0].Attachments) != 2 {
			t.Fatal(pending)
		}
	})
	designError(t, s.FailDesignTurn(ctx, first, 0, "failed", DesignTurnMeta{}), nil)
	_, second, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "next", Attachments: []DesignAttachment{{Name: "empty.txt", Mime: "text/plain"}}}, at.Add(-time.Hour))
	designError(t, err, nil)
	_, _, err = s.AddDesignTurn(ctx, 0, input, at)
	designError(t, err, nil)
	_, turns := readDesignChat(t, s, chat)
	t.Run("chat list excludes data", func(t *testing.T) {
		if len(turns) != 2 || turns[0].Model != input.Model || len(turns[0].Attachments) != 2 {
			t.Fatal(turns)
		}
		if _, exists := reflect.TypeFor[DesignAttachmentInfo]().FieldByName("Data"); exists {
			t.Fatal("chat attachment info exposes data")
		}
	})
	all, err := s.DesignAttachments(ctx, chat)
	designError(t, err, nil)
	if len(all) != 3 || all[0].TurnID != first || all[1].TurnID != first || all[2].TurnID != second || all[0].ID >= all[1].ID || all[1].ID >= all[2].ID {
		t.Fatal(all)
	}
	t.Run("attachment bytes and info", func(t *testing.T) {
		for i, want := range input.Attachments {
			got := all[i]
			info := turns[0].Attachments[i]
			if !bytes.Equal(got.Data, want.Data) || got.Name != want.Name || got.Mime != want.Mime || got.Size != int64(len(want.Data)) || info != (DesignAttachmentInfo{ID: got.ID, Name: got.Name, Mime: got.Mime, Size: got.Size}) {
				t.Fatal(got, info)
			}
			data, err := s.DesignAttachmentData(ctx, got.ID)
			designError(t, err, nil)
			if !reflect.DeepEqual(data, got) {
				t.Fatal(data, got)
			}
		}
	})
	if all[2].Size != 0 || len(all[2].Data) != 0 || turns[1].Attachments[0].Name != "empty.txt" {
		t.Fatal(all[2], turns[1])
	}
	_, err = s.DesignAttachmentData(ctx, 99999)
	designError(t, err, sql.ErrNoRows)
	none, err := s.DesignAttachments(ctx, 99999)
	designError(t, err, nil)
	if len(none) != 0 {
		t.Fatal(none)
	}
}

func checkDesignImageInputs(t *testing.T) {
	var jpg bytes.Buffer
	designError(t, jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 2, 3)), nil), nil)
	png := designPNG(t, 2, 3)
	limit := make([]byte, 5*1024*1024)
	copy(limit, designPNG(t, 2000, 2000))
	for _, tc := range []struct {
		name, mime, reason string
		data               []byte
	}{
		{"JPEG", "image/jpeg", "", jpg.Bytes()},
		{"limits inclusive", "image/png", "", limit},
		{"unsupported MIME", "image/gif", "MIME must be text/plain, image/png or image/jpeg", png},
		{"mismatched MIME", "image/jpeg", "image MIME does not match data", png},
		{"invalid data", "image/png", "image MIME does not match data", []byte("not an image")},
		{"invalid configuration", "image/png", "image configuration cannot be decoded", png[:8]},
		{"byte limit", "image/png", "image exceeds 5 MiB", append(limit, 0)},
		{"width limit", "image/png", "image dimensions exceed 2000 pixels", designPNG(t, 2001, 1)},
		{"height limit", "image/png", "image dimensions exceed 2000 pixels", designPNG(t, 1, 2001)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			ctx := context.Background()
			input := DesignTurnInput{Text: "image", Attachments: []DesignAttachment{{Name: "picture", Mime: tc.mime, Data: tc.data}}}
			chat, _, err := s.AddDesignTurn(ctx, 0, input, designAt())
			if tc.reason != "" {
				var attachmentError *DesignAttachmentError
				if !errors.As(err, &attachmentError) || attachmentError.Reason != tc.reason {
					t.Fatalf("error = %v; want DesignAttachmentError %q", err, tc.reason)
				}
				queueCounts(t, s, 0, 0, 0)
				return
			}
			designError(t, err, nil)
			files, err := s.DesignAttachments(ctx, chat)
			designError(t, err, nil)
			if len(files) != 1 || files[0].Mime != tc.mime || !bytes.Equal(files[0].Data, tc.data) {
				t.Fatal("image bytes changed", files)
			}
		})
	}
}

func checkStoreDesignAttachmentAtomic(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, turn := newDesignChat(t, s, "existing", at)
	designError(t, s.FailDesignTurn(ctx, turn, 0, "failed", DesignTurnMeta{}), nil)
	_, err := s.db.Exec(`CREATE TRIGGER reject_attachment BEFORE INSERT ON design_attachments WHEN NEW.name='second' BEGIN SELECT RAISE(ABORT,'attachment write failed'); END`)
	designError(t, err, nil)
	input := DesignTurnInput{Text: "atomic", Attachments: []DesignAttachment{{Name: "first", Mime: "text/plain"}, {Name: "second", Mime: "text/plain"}}}
	for _, target := range []int64{0, chat} {
		if _, _, err := s.AddDesignTurn(ctx, target, input, at.Add(time.Hour)); err == nil {
			t.Fatal("attachment write failure ignored")
		}
	}
	c, turns := readDesignChat(t, s, chat)
	if len(turns) != 1 || !c.UpdatedAt.Equal(at) || c.Pending {
		t.Fatal(c, turns)
	}
	for table, want := range map[string]int{"design_chats": 1, "design_turns": 1, "design_attachments": 0} {
		var count int
		designError(t, s.db.QueryRow("SELECT count(*) FROM "+table).Scan(&count), nil)
		if count != want {
			t.Fatalf("%s rows = %d; want %d", table, count, want)
		}
	}
}

func checkStoreDesignTurnStop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "design.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	t.Cleanup(func() { designError(t, s.Close(), nil) })
	ctx, at := context.Background(), designAt()
	chat, turn, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: "question", Attachments: []DesignAttachment{{Name: "note.txt", Mime: "text/plain", Data: []byte("keep me")}}}, at)
	designError(t, err, nil)
	_, _, err = s.saveDesignDraft(ctx, chat, 0, "", []byte(`{"id":"g","title":"draft"}`), at)
	designError(t, err, nil)
	other, otherTurn := newDesignChat(t, s, "other", at)
	otherBefore, otherTurns := readDesignChat(t, s, other)
	before, turnsBefore := readDesignChat(t, s, chat)
	attachments, err := s.DesignAttachments(ctx, chat)
	designError(t, err, nil)
	t.Run("reject invalid and mismatched targets", func(t *testing.T) {
		for _, ids := range [][2]int64{{0, turn}, {chat, 0}, {-1, turn}, {chat, -1}} {
			if err := s.StopDesignTurn(ctx, ids[0], ids[1], at); err == nil {
				t.Fatal("accepted invalid ids", ids)
			}
		}
		designError(t, s.StopDesignTurn(ctx, chat+100, turn, at), sql.ErrNoRows)
		designError(t, s.StopDesignTurn(ctx, chat, turn+100, at), sql.ErrNoRows)
		designError(t, s.StopDesignTurn(ctx, other, turn, at), ErrDesignTurnChatMismatch)
		after, turns := readDesignChat(t, s, chat)
		if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turnsBefore, turns) {
			t.Fatal("rejected stop changed chat", after, turns)
		}
	})
	stoppedAt := at.Add(time.Minute)
	designError(t, s.StopDesignTurn(ctx, chat, turn, stoppedAt), nil)
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	c, turns := readDesignChat(t, s, chat)
	want := turnsBefore[0]
	want.Error, want.AnsweredAt, want.Unread = DesignTurnStopped, stoppedAt, true
	before.Pending, before.Error, before.UnreadErrors = false, DesignTurnStopped, 1
	if !reflect.DeepEqual(c, before) || !reflect.DeepEqual(turns, []DesignTurn{want}) {
		t.Fatal(c, turns)
	}
	gotAttachments, err := s.DesignAttachments(ctx, chat)
	designError(t, err, nil)
	otherAfter, gotOtherTurns := readDesignChat(t, s, other)
	if !reflect.DeepEqual(attachments, gotAttachments) || !reflect.DeepEqual(otherBefore, otherAfter) || !reflect.DeepEqual(otherTurns, gotOtherTurns) {
		t.Fatal("stop changed attachments or another chat")
	}
	pending, err := s.PendingDesignTurns(ctx)
	designError(t, err, nil)
	if len(pending) == 0 || pending[0].ID != otherTurn {
		t.Fatal("stopped turn remained pending", pending)
	}
	designError(t, s.StopDesignTurn(ctx, chat, turn, at.Add(2*time.Minute)), ErrDesignTurnNotPending)
	_, turns = readDesignChat(t, s, chat)
	if !reflect.DeepEqual(turns, []DesignTurn{want}) {
		t.Fatal("repeated stop changed timestamp", turns)
	}
	t.Run("single winner", testDesignStopWinner)
	t.Run("write failure", testDesignStopWriteFailure)
}

func designPNG(t *testing.T, width, height int) []byte {
	var b bytes.Buffer
	designError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, width, height))), nil)
	return b.Bytes()
}

func testDesignStopWriteFailure(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, turn := newDesignChat(t, s, "question", at)
	before, turnsBefore := readDesignChat(t, s, chat)
	_, err := s.db.Exec(`CREATE TRIGGER reject_design_stop BEFORE UPDATE OF error ON design_turns BEGIN SELECT RAISE(ABORT,'stop write failed'); END`)
	designError(t, err, nil)
	if err := s.StopDesignTurn(ctx, chat, turn, at); err == nil {
		t.Fatal("write failure ignored")
	}
	after, turns := readDesignChat(t, s, chat)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turnsBefore, turns) {
		t.Fatal("failed write changed state", after, turns)
	}
}

func testDesignStopWinner(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	for _, first := range []string{"stop", "reply", "failure"} {
		chat, turn := newDesignChat(t, s, first, at)
		switch first {
		case "stop":
			designError(t, s.StopDesignTurn(ctx, chat, turn, at), nil)
			if err := s.AnswerDesignTurn(ctx, turn, 99, "late", DesignTurnMeta{}, at.Add(time.Minute)); err == nil {
				t.Fatal("late answer accepted")
			}
			designError(t, s.FailDesignTurn(ctx, turn, 99, "late failure", DesignTurnMeta{}), nil)
		case "reply":
			designError(t, s.AnswerDesignTurn(ctx, turn, 17, "answer", DesignTurnMeta{}, at), nil)
		case "failure":
			designError(t, s.FailDesignTurn(ctx, turn, 17, "failure", DesignTurnMeta{}), nil)
		}
		before, turnsBefore := readDesignChat(t, s, chat)
		designError(t, s.StopDesignTurn(ctx, chat, turn, at.Add(time.Minute)), ErrDesignTurnNotPending)
		after, turns := readDesignChat(t, s, chat)
		if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turnsBefore, turns) {
			t.Fatal(first, after, turns)
		}
		if first == "stop" && (turns[0].Error != DesignTurnStopped || turns[0].Answer != "" || turns[0].RunID != 0 || !turns[0].AnsweredAt.Equal(at)) {
			t.Fatal("reply overwrote stop", turns)
		}
	}
	chat, turn := newDesignChat(t, s, "registered", at)
	designError(t, s.AnswerDesignTurn(ctx, turn, 17, "answer", DesignTurnMeta{}, at), nil)
	_, _, err := s.saveDesignDraft(ctx, chat, 0, "", []byte(`{"id":"g"}`), at)
	designError(t, err, nil)
	_, err = s.db.ExecContext(ctx, `UPDATE design_chats SET registering_revision=1 WHERE id=?`, chat)
	designError(t, err, nil)
	// A registered chat keeps taking input; the completed turn is simply not pending.
	designError(t, s.StopDesignTurn(ctx, chat, turn, at), ErrDesignTurnNotPending)
	_, err = s.db.ExecContext(ctx, `UPDATE design_chats SET goal_id='g',registered_at=?,registering_revision=NULL WHERE id=?`, timestamp(at), chat)
	designError(t, err, nil)
	designError(t, s.StopDesignTurn(ctx, chat, turn, at), ErrDesignTurnNotPending)
}
