package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func designPNG(t *testing.T, width, height int) []byte {
	var b bytes.Buffer
	designError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, width, height))), nil)
	return b.Bytes()
}

func TestStoreDesignInputReadback(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, turn := newDesignChat(t, s, "input", at)
	run := fieldRun(t, s, "design", "", true)
	designError(t, s.SetDesignTurnRun(ctx, turn, run), nil)
	designError(t, s.AnswerDesignTurn(ctx, turn, run, "published", DesignTurnMeta{}, at), nil)
	state, err := s.DesignInputState(ctx, chat)
	designError(t, err, nil)
	// The reply is durable, but file cleanup still owns an open run.
	if state.CurrentRun != run || state.QueuePaused || state.RegisteringTurnID != nil || state.LastDesignTurnID == nil || *state.LastDesignTurnID != turn {
		t.Fatal(state)
	}
	designError(t, s.FinishRun(ctx, run, "succeeded", "", "null", Usage{}, at), nil)
	state, err = s.DesignInputState(ctx, chat)
	designError(t, err, nil)
	if state.CurrentRun != 0 {
		t.Fatal(state)
	}
	_, err = s.DesignInputState(ctx, 9999)
	designError(t, err, sql.ErrNoRows)
}

func TestStoreFindDesignOriginalRequest(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, accepted := queuedTurn(t, s, "original")
	current, err := s.EditDesignQueue(ctx, chat, accepted.ID, 0, DesignTurnInput{Text: "edited", Model: "different"}, at)
	designError(t, err, nil)
	original := queueInput("original")
	original.Model = "newly resolved default"
	found, err := s.FindDesignRequest(ctx, chat, 0, "", original)
	designError(t, err, nil)
	if !reflect.DeepEqual(found, current) {
		t.Fatal(found, current)
	}
	original.Text = current.Text
	_, err = s.FindDesignRequest(ctx, chat, 0, "", original)
	designError(t, err, ErrDesignRequestChanged)
	original.RequestID = ""
	original.Mode = "send"
	_, err = s.FindDesignRequest(ctx, chat, 0, "", original)
	designError(t, err, sql.ErrNoRows)
}

func TestStoreDesignDeleteRequest(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "delete.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	other, err := Open(path)
	designError(t, err, nil)
	defer other.Close()
	chat, _ := decisionProposal(t, s, "delete")
	input := DesignTurnInput{Text: " \n초안삭제 r1\t ", RequestID: "delete-1", AcceptsChoices: true, RequestedModel: []byte(`{"provider":"invalid","model":"offline","effort":"invalid"}`)}
	start := make(chan struct{})
	type result struct {
		decision DesignDecision
		err      error
	}
	results := make(chan result, 2)
	for _, writer := range []*Store{s, other} {
		go func(writer *Store) {
			<-start
			d, err := writer.BeginDesignDecision(context.Background(), chat, input, designAt())
			results <- result{d, err}
		}(writer)
	}
	close(start)
	first, second := <-results, <-results
	designError(t, first.err, nil)
	designError(t, second.err, nil)
	if first.decision.TurnID == 0 || first.decision.TurnID != second.decision.TurnID {
		t.Fatal(first, second)
	}
	found, err := s.FindDesignRequest(context.Background(), chat, 0, "", input)
	designError(t, err, nil)
	c, turns := readDesignChat(t, s, chat)
	if found.ID != first.decision.TurnID || found.Delivery != "done" || !found.AcceptsChoices || c.Revision != 2 || len(turns) != 2 {
		t.Fatal(found, c, turns)
	}
	input.Text = "other input"
	_, err = s.AcceptDesignTurn(context.Background(), chat, input, designAt())
	designError(t, err, ErrDesignRequestChanged)
	_, err = s.BeginDesignDecision(context.Background(), chat, input, designAt())
	designError(t, err, ErrDesignRequestChanged)
}

func TestStoreDesignDeleteRequestAtomic(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	chat, _ := decisionProposal(t, s, "delete")
	before, turns := readDesignChat(t, s, chat)
	_, err := s.db.Exec(`CREATE TEMP TRIGGER reject_delete_input BEFORE INSERT ON design_turns WHEN NEW.request_id='delete-fail' BEGIN SELECT RAISE(ABORT,'input failed'); END`)
	designError(t, err, nil)
	input := DesignTurnInput{Text: "초안삭제 r1", RequestID: "delete-fail"}
	_, err = s.BeginDesignDecision(context.Background(), chat, input, designAt())
	if err == nil || !strings.Contains(err.Error(), "input failed") {
		t.Fatal(err)
	}
	after, now := readDesignChat(t, s, chat)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, now) {
		t.Fatal(before, after, turns, now)
	}
	_, err = s.FindDesignRequest(context.Background(), chat, 0, "", input)
	designError(t, err, sql.ErrNoRows)
	_, err = s.db.Exec(`DROP TRIGGER reject_delete_input`)
	designError(t, err, nil)
	_, err = s.BeginDesignDecision(context.Background(), chat, input, designAt())
	designError(t, err, nil)
}

func TestStoreDesignAttachments(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	input := DesignTurnInput{Text: "files", Model: `{"provider":"codex","model":"test","effort":"high","context_tokens":200000}`, Attachments: []DesignAttachment{
		{Name: "notes.md", Mime: "text/plain", Data: []byte("설계\ntext"), Size: 999},
		{Name: "picture.png", Mime: "image/png", Data: designPNG(t, 2, 3)},
	}}
	chat, first, err := s.AddDesignTurn(ctx, 0, input, at)
	designError(t, err, nil)
	t.Run("pending input", func(t *testing.T) {
		pending, err := s.PendingDesignTurn(ctx)
		designError(t, err, nil)
		if pending == nil || pending.ID != first || pending.Model != input.Model || len(pending.Attachments) != 2 {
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

func TestStoreDesignAttachmentRejections(t *testing.T) {
	t.Parallel()
	pngData := designPNG(t, 2, 3)
	fullImage := append(bytes.Clone(pngData), make([]byte, 5*1024*1024-len(pngData))...)
	text := func(data []byte) DesignAttachment {
		return DesignAttachment{Name: "a.txt", Mime: "text/plain", Data: data}
	}
	img := func(data []byte) DesignAttachment {
		return DesignAttachment{Name: "a.png", Mime: "image/png", Data: data}
	}
	cases := []struct {
		name  string
		files []DesignAttachment
	}{
		{"six files", []DesignAttachment{text(nil), text(nil), text(nil), text(nil), text(nil), text(nil)}},
		{"empty name", []DesignAttachment{{Mime: "text/plain"}}},
		{"long name", []DesignAttachment{{Name: strings.Repeat("설", 67), Mime: "text/plain"}}},
		{"slash", []DesignAttachment{{Name: "a/b", Mime: "text/plain"}}},
		{"backslash", []DesignAttachment{{Name: "a\\b", Mime: "text/plain"}}},
		{"name NUL", []DesignAttachment{{Name: "a\x00b", Mime: "text/plain"}}},
		{"MIME mismatch", []DesignAttachment{{Name: "a.jpg", Mime: "image/jpeg", Data: pngData}}},
		{"webp", []DesignAttachment{{Name: "a.webp", Mime: "image/webp", Data: pngData}}},
		{"text NUL", []DesignAttachment{text([]byte("a\x00b"))}},
		{"invalid UTF-8", []DesignAttachment{text([]byte{0xff})}},
		{"text total", []DesignAttachment{text(bytes.Repeat([]byte("a"), 128*1024)), text(bytes.Repeat([]byte("b"), 129*1024))}},
		{"image size", []DesignAttachment{img(append(bytes.Clone(fullImage), 0))}},
		{"invalid image config", []DesignAttachment{img(pngData[:8])}},
		{"wide image", []DesignAttachment{img(designPNG(t, 2001, 1))}},
		{"tall image", []DesignAttachment{img(designPNG(t, 1, 2001))}},
		{"total size", []DesignAttachment{img(fullImage), img(fullImage), text([]byte("x"))}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			ctx := context.Background()
			chat, turn := newDesignChat(t, s, "existing", designAt())
			designError(t, s.FailDesignTurn(ctx, turn, 0, "failed", DesignTurnMeta{}), nil)
			for _, target := range []int64{0, chat} {
				_, _, err := s.AddDesignTurn(ctx, target, DesignTurnInput{Text: "rejected", Attachments: tc.files}, designAt())
				var invalid *DesignAttachmentError
				if !errors.As(err, &invalid) || invalid.Reason == "" || err.Error() != "design attachment: "+invalid.Reason {
					t.Fatalf("got %v; want attachment error", err)
				}
			}
			for table, want := range map[string]int{"design_chats": 1, "design_turns": 1, "design_attachments": 0} {
				var count int
				designError(t, s.db.QueryRow("SELECT count(*) FROM "+table).Scan(&count), nil)
				if count != want {
					t.Fatalf("%s rows = %d; want %d", table, count, want)
				}
			}
		})
	}
}

func TestStoreDesignAttachmentBoundaries(t *testing.T) {
	t.Parallel()
	var jpg bytes.Buffer
	designError(t, jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 1, 2000)), nil), nil)
	pngData := designPNG(t, 2000, 1)
	padded := append(bytes.Clone(pngData), make([]byte, 5*1024*1024-len(pngData))...)
	cases := [][]DesignAttachment{
		{{Name: strings.Repeat("a", 200), Mime: "text/plain", Data: bytes.Repeat([]byte("a"), 256*1024)}},
		{{Name: "a.jpg", Mime: "image/jpeg", Data: jpg.Bytes()}},
		{{Name: "a.png", Mime: "image/png", Data: padded}, {Name: "b.png", Mime: "image/png", Data: padded}},
		{{Name: "1", Mime: "text/plain"}, {Name: "2", Mime: "text/plain"}, {Name: "3", Mime: "text/plain"}, {Name: "4", Mime: "text/plain"}, {Name: "5", Mime: "text/plain"}},
	}
	s := newStore(t)
	for _, files := range cases {
		_, _, err := s.AddDesignTurn(context.Background(), 0, DesignTurnInput{Text: "boundary", Attachments: files}, designAt())
		designError(t, err, nil)
	}
}

func TestStoreDesignAttachmentAtomic(t *testing.T) {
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

func TestStoreDesignTurnMeta(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, first := newDesignChat(t, s, "question", at)
	answered := DesignTurnMeta{AnsweredModel: "codex/test", ContextUsed: 150, ContextWindow: 200000}
	run := designRun(t, s, "succeeded", Usage{Input: 170, CachedInput: 120, Output: 13})
	designError(t, s.AnswerDesignTurn(ctx, first, run, "answer", answered, at), nil)
	_, second, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "next", Model: `{"provider":"claude","model":"test","effort":"high","context_tokens":1000000}`}, at)
	designError(t, err, nil)
	failed := DesignTurnMeta{AnsweredModel: "claude/test", ContextUsed: 250, ContextWindow: 1000000}
	run2 := designRun(t, s, "failed", Usage{Input: 270, CachedInput: 180, Output: 19})
	designError(t, s.FailDesignTurn(ctx, second, run2, "failed", failed), nil)
	designError(t, s.FailDesignTurn(ctx, first, run2, "late", failed), nil)
	if err := s.AnswerDesignTurn(ctx, second, run, "late", answered, at); err == nil {
		t.Fatal("failed turn answered")
	}
	_, turns := readDesignChat(t, s, chat)
	if len(turns) != 2 {
		t.Fatal(turns)
	}
	want := []DesignTurn{
		{ID: first, ChatID: chat, RunID: run, Text: "question", Answer: "answer", CreatedAt: at, AnsweredAt: at, Cached: 120, Uncached: 50, Output: 13, AnsweredModel: answered.AnsweredModel, ContextUsed: answered.ContextUsed, ContextWindow: answered.ContextWindow},
		{ID: second, ChatID: chat, RunID: run2, Text: "next", Error: "failed", CreatedAt: at, Cached: 180, Uncached: 90, Output: 19, Model: `{"provider":"claude","model":"test","effort":"high","context_tokens":1000000}`, AnsweredModel: failed.AnsweredModel, ContextUsed: failed.ContextUsed, ContextWindow: failed.ContextWindow},
	}
	if !reflect.DeepEqual(turns, want) {
		t.Fatal(turns, want)
	}
}

func TestOpenAddsDesignTurnColumns(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "old.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	ctx, at := context.Background(), designAt()
	chat, first := newDesignChat(t, s, "old question", at)
	designError(t, s.AnswerDesignTurn(ctx, first, 0, "old answer", DesignTurnMeta{}, at), nil)
	_, err = s.db.Exec("DROP TABLE design_attachments")
	designError(t, err, nil)
	for _, name := range []string{"model", "answered_model", "context_used", "context_window"} {
		_, err = s.db.Exec("ALTER TABLE design_turns DROP COLUMN " + name)
		designError(t, err, nil)
	}
	designError(t, s.Close(), nil)
	for range 2 {
		s, err = Open(path)
		designError(t, err, nil)
		_, turns := readDesignChat(t, s, chat)
		if turns[0].Text != "old question" || turns[0].Answer != "old answer" || turns[0].Model != "" || turns[0].AnsweredModel != "" || turns[0].ContextUsed != 0 || turns[0].ContextWindow != 0 {
			t.Fatal(turns)
		}
		_, turn, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "new", Model: "chosen", Attachments: []DesignAttachment{{Name: "new.txt", Mime: "text/plain", Data: []byte("new")}}}, at)
		designError(t, err, nil)
		designError(t, s.FailDesignTurn(ctx, turn, 0, "failed", DesignTurnMeta{AnsweredModel: "provider/model", ContextUsed: 10, ContextWindow: 100}), nil)
		all, err := s.DesignAttachments(ctx, chat)
		designError(t, err, nil)
		if len(all) == 0 || !bytes.Equal(all[len(all)-1].Data, []byte("new")) {
			t.Fatal(all)
		}
		designError(t, s.Close(), nil)
	}
}
