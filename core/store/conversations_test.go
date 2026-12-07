package store_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func fixtureConversation(t *testing.T) (*store.Store, store.Conversation) {
	t.Helper()
	home := testdir.Home(t)
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	c, err := db.CreateConversation(home, "", filepath.Join(home, "conversations"), "default", config.Target{}, store.HumanWord{Body: "첫 말\n 원문  ", Images: []string{"a.png"}}, nil)
	if err != nil || c.ID != "C-1" || c.Title != "첫 말" {
		t.Fatal(c, err)
	}
	return db, c
}

func TestConversationTaskOrigin(t *testing.T) {
	db, c := fixtureConversation(t)
	word, err := db.HumanWord(c.ID, 1)
	if err != nil || word.Body != "첫 말\n 원문  " || len(word.Images) != 1 {
		t.Fatal(word, err)
	}
	seq, err := db.AddHumanWord(c.ID, store.HumanWord{Body: "둘"})
	if err != nil || seq != 2 {
		t.Fatal(seq, err)
	}
	if _, err := db.AddConversationTask(c.ID, c.Repo, "main", nil, []int{1}); err == nil {
		t.Fatal("도우미가 받지 않은 말로 등록됨")
	}
	take(t, db, c.ID, false, 1, 2)
	if _, err := db.AddConversationTask(c.ID, c.Repo, "main", nil, []int{1}); err != nil {
		t.Fatal(err)
	}
	// A word held for the end of a turn keeps later words, delivered before it, for the next Task.
	for _, w := range []store.HumanWord{{Body: "끝나면", Delivery: "later"}, {Body: "다음 Task"}} {
		if _, err := db.AddHumanWord(c.ID, w); err != nil {
			t.Fatal(err)
		}
	}
	take(t, db, c.ID, false, 4)
	origin := func(want ...int) {
		t.Helper()
		id, err := db.AddConversationTask(c.ID, c.Repo, "main", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		o, err := db.Origin(id)
		var got []int
		for _, w := range o.Words {
			got = append(got, w.Seq)
		}
		if err != nil || !slices.Equal(got, want) {
			t.Fatal(got, err)
		}
	}
	origin()
	take(t, db, c.ID, true, 3)
	origin(3, 4)
}

func TestWordDelivery(t *testing.T) {
	db, c := fixtureConversation(t)
	for _, w := range []store.HumanWord{{Body: "끝나면", Delivery: "later"}, {Body: "바로"}} {
		if _, err := db.AddHumanWord(c.ID, w); err != nil {
			t.Fatal(err)
		}
	}
	pending := func(all bool, want ...int) {
		t.Helper()
		words, err := db.PendingWords(c.ID, all)
		var got []int
		for _, w := range words {
			got = append(got, w.Seq)
		}
		if err != nil || !slices.Equal(got, want) {
			t.Fatal(all, got, err)
		}
	}
	pending(false, 1, 3)
	pending(true, 1, 2, 3)
	if err := db.SetWordDelivery(c.ID, 2, "now"); err != nil {
		t.Fatal(err)
	}
	pending(false, 1, 2, 3)
	if err := db.SetWordDelivery(c.ID, 3, "withdrawn"); err != nil {
		t.Fatal(err)
	}
	pending(true, 1, 2)
	take(t, db, c.ID, false, 1, 2)
	pending(true)
	humans(t, db, c.ID, 1, 2)
	for seq, delivery := range map[int]string{1: "bogus", 2: "later", 3: "now"} {
		if err := db.SetWordDelivery(c.ID, seq, delivery); err == nil {
			t.Fatal(seq, delivery)
		}
	}
	// A word taken but missing from the transcript goes back, and leaves the conversation.
	if err := db.ReturnWords(c.ID, []int{1}); err != nil {
		t.Fatal(err)
	}
	pending(false, 2)
	humans(t, db, c.ID, 1)
	take(t, db, c.ID, false, 2)
	humans(t, db, c.ID, 1, 2)
}

func take(t *testing.T, db *store.Store, id string, all bool, want ...int) {
	t.Helper()
	words, err := db.TakeWords(id, all)
	var got []int
	for _, w := range words {
		got = append(got, w.Seq)
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
}

// humans checks the words placed in the conversation, oldest first.
func humans(t *testing.T, db *store.Store, id string, want ...int) {
	t.Helper()
	events, err := db.ConversationEvents(id, 0, 100)
	var got []int
	for _, e := range slices.Backward(events) {
		var data struct{ Seq int }
		if e.Role == "human" && json.Unmarshal(e.Data, &data) == nil {
			got = append(got, data.Seq)
		}
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
}

func TestConversationWithdraw(t *testing.T) {
	db, c := fixtureConversation(t)
	id, err := db.AddConversationTask(c.ID, c.Repo, "main", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	mid, err := db.TellFrom(c.ID, id, "메시지")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Withdraw(id, mid); err != nil {
		t.Fatal(err)
	}
	mid2, err := db.TellFrom(c.ID, id, "다음 메시지")
	if err != nil || mid2 <= mid {
		t.Fatal(mid2, err)
	}
	rowsToSend, finish, err := db.BeginDelivery(t.Context(), id)
	if err != nil || len(rowsToSend) != 1 || rowsToSend[0].ID != mid2 {
		t.Fatal(rowsToSend, err)
	}
	if err := finish(true); err != nil {
		t.Fatal(err)
	}
	if err := db.Withdraw(id, mid2); err == nil {
		t.Fatal(err)
	}
}

func TestConversationTodo(t *testing.T) {
	db, c := fixtureConversation(t)
	if err := db.SetTodos(c.ID, []store.Todo{{Body: "할 일", Status: "todo", SourceSeq: new(1)}}, false); err != nil {
		t.Fatal(err)
	}
	if err := db.SetTodos(c.ID, []store.Todo{{Body: "없는 원문", Status: "done", SourceSeq: new(9)}}, false); err == nil {
		t.Fatal("invalid seq accepted")
	}
	items, err := db.Todos(c.ID)
	if err != nil || len(items) != 1 || items[0].Body != "할 일" {
		t.Fatal(items, err)
	}
	if err := db.SetTodos(c.ID, items, true); err != nil {
		t.Fatal(err)
	}
	messages, err := db.Notices(c.ID, 0)
	if err != nil || len(messages) != 1 {
		t.Fatal(messages, err)
	}
}

func TestConversationNotice(t *testing.T) {
	db, c := fixtureConversation(t)
	id, err := db.AddConversationTask(c.ID, c.Repo, "main", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Decision(id, store.Decision{Kind: "landing", Actor: "harness", Choice: "main 123", Reason: "push 성공"}); err != nil {
		t.Fatal(err)
	}
	notices, err := db.Notices(c.ID, 0)
	if err != nil || len(notices) != 1 {
		t.Fatal(notices, err)
	}
	first := notices[0]
	notices, err = db.Notices(c.ID, 0)
	if err != nil || len(notices) != 1 || notices[0] != first {
		t.Fatal(notices, err)
	}
	notices, err = db.Notices(c.ID, first.ID)
	if err != nil || len(notices) != 0 {
		t.Fatal(notices, err)
	}
	events, err := db.ConversationEvents(c.ID, 0, 1)
	if err != nil || len(events) != 1 || events[0].Role != "notice" {
		t.Fatal(events, err)
	}
}

func TestConversationActivity(t *testing.T) {
	db, c := fixtureConversation(t)
	if err := db.ConversationEvent(c.ID, "assistant", "turn", "모델 답", map[string]int{"offset": 42}); err != nil {
		t.Fatal(err)
	}
	if err := db.ConversationEvent(c.ID, "idle", "status", "기다림"); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Conversations(c.Repo)
	if err != nil || len(rows) != 1 || !rows[0].Unread || rows[0].Status != "idle" {
		t.Fatal(rows, err)
	}
	if err := db.SeeConversation(c.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.ConversationEvent(c.ID, "idle", "status", "기다림"); err != nil {
		t.Fatal(err)
	}
	seen, err := db.Conversation(c.ID)
	if err != nil || seen.Unread {
		t.Fatal(seen, err)
	}
}

func TestConversationsAttentionFirst(t *testing.T) {
	db, c := fixtureConversation(t)
	home := filepath.Dir(filepath.Dir(c.Dir))
	newer, err := db.CreateConversation(home, "", filepath.Join(home, "conversations"), "default", config.Target{}, store.HumanWord{Body: "둘째"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range [][2]string{{c.ID, "permission"}, {newer.ID, "idle"}} {
		if err := db.ConversationEvent(e[0], e[1], "status", ""); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := db.Conversations("")
	if err != nil || len(rows) != 2 || rows[0].ID != c.ID {
		t.Fatal(rows, err)
	}
}

// A withdrawal racing the assistant's take either wins and the word never goes,
// or is refused because the word went.
func TestWithdrawRacesTake(t *testing.T) {
	db, c := fixtureConversation(t)
	take(t, db, c.ID, false, 1)
	for i := range 20 {
		seq, err := db.AddHumanWord(c.ID, store.HumanWord{Body: "경주"})
		if err != nil {
			t.Fatal(err)
		}
		withdrawn := make(chan error, 1)
		go func() { withdrawn <- db.SetWordDelivery(c.ID, seq, "withdrawn") }()
		words, err := db.TakeWords(c.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		if (<-withdrawn == nil) == (len(words) == 1) {
			t.Fatal(i, words)
		}
	}
}
