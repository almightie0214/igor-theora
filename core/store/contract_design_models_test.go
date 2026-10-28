package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesignChatModels(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	first := `{"provider":"codex","model":"first","effort":"high","context_tokens":100}`
	second := `{"provider":"claude","model":"second","effort":"low","context_tokens":200}`
	d, err := s.AcceptDesignTurn(ctx, 0, DesignTurnInput{Text: "first", Model: first}, at)
	designError(t, err, nil)
	designError(t, s.SetDesignChatModel(ctx, d.ChatID, second, at), nil)
	queued, err := s.AcceptDesignTurn(ctx, d.ChatID, DesignTurnInput{Text: "queued", Mode: "queue", RequestID: "queued", Model: first}, at)
	designError(t, err, nil)
	if queued.Model != second {
		t.Fatal("omission did not use room", queued)
	}
	edited, err := s.EditDesignQueue(ctx, d.ChatID, queued.ID, 0, DesignTurnInput{Text: "edited", Model: first, RequestedModel: json.RawMessage(first)}, at)
	designError(t, err, nil)
	c, turns := readDesignChat(t, s, d.ChatID)
	if c.Model != first || edited.Model != first || turns[0].Model != first {
		t.Fatal(c, turns, edited)
	}
	_, err = s.EditDesignQueue(ctx, d.ChatID, queued.ID, 0, DesignTurnInput{Text: "stale", Model: second, RequestedModel: json.RawMessage(second)}, at)
	designError(t, err, ErrDesignQueueChanged)
	c, _ = readDesignChat(t, s, d.ChatID)
	if c.Model != first {
		t.Fatal("rejected edit changed room", c)
	}
	_, err = s.CancelDesignQueue(ctx, d.ChatID, queued.ID, 1, at)
	designError(t, err, nil)
	designError(t, s.AnswerDesignTurnThen(ctx, d.ID, 0, "review now", DesignTurnMeta{}, at, &DesignTurnNext{Kind: "review", Text: "review"}), nil)
	_, turns = readDesignChat(t, s, d.ChatID)
	review := turns[len(turns)-1]
	if review.Model != "" {
		t.Fatal("review must use independent reviewer", review)
	}
	designError(t, s.SetDesignChatModel(ctx, d.ChatID, second, at), nil)
	designError(t, s.AnswerDesignTurnThen(ctx, review.ID, 0, "changes", DesignTurnMeta{}, at, &DesignTurnNext{Kind: "revise", Text: "findings"}), nil)
	_, turns = readDesignChat(t, s, d.ChatID)
	if turns[len(turns)-1].Model != second {
		t.Fatal("revise did not snapshot room", turns)
	}
	assistant, err := s.AddDesignChat(ctx, "sandbox", nil, at)
	designError(t, err, nil)
	designError(t, s.SetDesignChatModel(ctx, assistant, second, at), nil)
	input := DesignTurnInput{Text: "question", Model: first, RequestID: "stored-input"}
	id, err := s.AcceptDesignTurn(ctx, assistant, input, at)
	designError(t, err, nil)
	_, turns = readDesignChat(t, s, assistant)
	if turns[0].Model != second {
		t.Fatal("Telegram ignored room", turns)
	}
	designError(t, s.SetDesignChatModel(ctx, assistant, first, at), nil)
	again, err := s.AcceptDesignTurn(ctx, assistant, input, at)
	designError(t, err, nil)
	if again.ID != id.ID {
		t.Fatal("Telegram duplicated input", again, id)
	}
}

func TestDesignChatModelAddition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "model.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	ctx, at := context.Background(), designAt()
	chat, _ := newDesignChat(t, s, "old", at)
	snapshot := `{"provider":"codex","model":"last","effort":"high","service_tier":"priority","context_tokens":100,"fallback":[{"Model":"other"}]}`
	_, err = s.db.Exec(`UPDATE design_turns SET model=? WHERE chat_id=?`, snapshot, chat)
	designError(t, err, nil)
	_, err = s.db.Exec(`ALTER TABLE design_chats DROP COLUMN model`)
	designError(t, err, nil)
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	c, _ := readDesignChat(t, s, chat)
	if strings.Contains(c.Model, "fallback") || !strings.Contains(c.Model, `"model":"last"`) {
		t.Fatal(c)
	}
	designError(t, s.SetDesignChatModel(ctx, chat, `{"model":"chosen"}`, at), nil)
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	c, _ = readDesignChat(t, s, chat)
	if c.Model != `{"model":"chosen"}` {
		t.Fatal("Open overwrote room selection", c)
	}
}
