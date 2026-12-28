package main_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// A person goes back to before one of their words, also past a compaction and with a console that starts anew. The model
// gets nothing of what was gone back over and reads the rest from its cache. No word of the person's is lost.
func TestChatRewind(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	provider := make(chatProvider)
	s := chatConnect(t, home, profile, projectRepo(t), provider.chatServe)
	s.chatReady(provider)
	const sew, burn, during, count, waits, typed = "Sew the pages.", "Burn the cover.", "Keep the ashes.", "Count them.", "Weigh them later.", "Half a"
	s.sendMessage(s.path, sew)
	receive(t, provider, s.events, sew).reply <- testdir.Text("Sewn.")
	s.chatFinish(sew)

	s.sendMessage(s.path, burn)
	burning := receive(t, provider, s.events, burn)
	s.chatQueue(during, true)
	s.chatDelivery(during, "now")
	burning.reply <- testdir.CallReply("read", "path", "CLAUDE.md")
	receive(t, provider, s.events, during).reply <- testdir.Text("Burnt.")
	s.chatFinish(burn)
	s.sendMessage(s.path, count)
	receive(t, provider, s.events, count)
	s.chatQueue(waits, true)
	s.call("PUT", s.path+"/drafts", map[string]any{"input": map[string]string{"text": typed}}, 200)

	seq := startedTurn(t, s.view(s.path), burn)
	s.call("POST", s.path+"/rewind", conversation.RewindWish{Seq: seq, What: "both", Last: seq}, 409)
	before := said(s.view(s.path))
	wentBack := func() int64 {
		t.Helper()
		back := s.goBack(s.path, seq, "both", 200)
		v := s.view(s.path)
		if got := said(v); v.Status != "idle" || len(v.Waiting) != 0 || !slices.Equal(got, before[:4]) {
			t.Fatalf("after going back: %q, %s, waiting %+v", got, v.Status, v.Waiting)
		}
		if d := s.drafts(s.path); d.Input.Text != strings.Join([]string{burn, during, waits}, "\n\n") || len(d.Stash) != 1 || d.Stash[0].Text != typed {
			t.Fatalf("the message box after going back: %+v", d)
		}
		return back.Rewind
	}
	undo := func(event int64, want int) {
		t.Helper()
		s.call("POST", fmt.Sprintf("%s/rewound/%d/undo", s.path, event), map[string]any{"files": true}, want)
	}
	event := wentBack()
	var gone struct{ Items []conversation.Item }
	s.get(fmt.Sprintf("%s/rewound/%d", s.path, event), &gone)
	if got := said(conversation.View{Items: gone.Items}); !slices.Equal(got, before[4:]) {
		t.Fatalf("what was gone back over: %q, want %q", got, before[4:])
	}
	undo(event, 200)
	v := s.view(s.path)
	if d := s.drafts(s.path); !slices.Equal(said(v), before) || len(v.Waiting) != 1 || v.Waiting[0].Body != waits || d.Input.Text != "" || len(d.Stash) != 1 {
		t.Fatalf("after it was taken back: %q, waiting %+v, box %+v", said(v), v.Waiting, d)
	}
	s.call("PUT", s.path+"/drafts", map[string]any{"input": map[string]string{"text": typed}, "drop": s.drafts(s.path).Stash[0].ID}, 200)
	event = wentBack()

	s.stop()
	s.testConsole = startConsole(t, home, profile, testdir.ModelServer(t, provider.chatServe))
	s.waitCleanup()
	s.events = s.testConsole.events(t.Context(), "")
	const cloth = "Cover it in cloth."
	s.sendMessage(s.path, cloth)
	covering := receive(t, provider, s.events, cloth)
	checkWentBack(t, covering.input, burning.input, burn, during, "Burnt.", count, waits)
	undo(event, 400)
	covering.reply <- using(testdir.Text("Covered."), 40000, 0, 10)
	s.chatFinish(cloth)

	s.call("POST", s.path+"/compact", map[string]any{}, 200)
	receive(t, provider, s.events, "notes").reply <- notes("Covers are cloth.")
	waitConsole(t, s.events, "the compaction", func() bool { v := s.view(s.path); return v.Status == "idle" && len(lines(v, "compact")) == 1 })
	const press, leather = "Press it.", "Cover it in leather."
	s.sendMessage(s.path, press)
	receive(t, provider, s.events, press).reply <- testdir.Text("Pressed.")
	s.chatFinish(press)
	seq = startedTurn(t, s.view(s.path), cloth)
	s.goBack(s.path, seq, "talk", 200)
	s.sendMessage(s.path, leather)
	again := receive(t, provider, s.events, leather)
	checkWentBack(t, again.input, covering.input, cloth, "Covered.", "Covers are cloth.", press, burn)
	again.reply <- testdir.Text("Covered.")
	s.chatFinish(leather)
	answeredAgain(t, s, provider)
	stoppedEarly(t, s, provider)
	commentedAgain(t, s, provider)
}

// answeredAgain has the last answer given again. The model gets the words, also those added while it was at work, and
// nothing of the answer.
func answeredAgain(t *testing.T, s *chatSession, provider chatProvider) {
	t.Helper()
	const title, gilt, answer = "Set the title.", "In gilt.", "Set in black."
	s.sendMessage(s.path, title)
	first := receive(t, provider, s.events, title)
	s.chatQueue(gilt, true)
	s.chatDelivery(gilt, "now")
	first.reply <- testdir.CallReply("read", "path", "CLAUDE.md")
	receive(t, provider, s.events, gilt).reply <- testdir.Text(answer)
	s.chatFinish(title)
	v := s.view(s.path)
	s.call("POST", s.path+"/rewind", conversation.RewindWish{Seq: startedTurn(t, v, title), What: "talk", Last: v.Words[len(v.Words)-1].Seq, Again: true}, 200)
	next := receive(t, provider, s.events, "the words again")
	if !testdir.HasMessage(next.input, "user", title) || !testdir.HasMessage(next.input, "user", gilt) || testdir.ContainsText(next.input, answer) {
		t.Fatalf("what the model answers again: %+v", next.input.Items)
	}
	next.reply <- testdir.Text("Set in gilt.")
	s.chatFinish(gilt)
	if got := said(s.view(s.path)); !slices.Equal(got[len(got)-3:], []string{title, gilt, "Set in gilt."}) {
		t.Fatalf("after it answered again: %q", got)
	}
}

// stoppedEarly stops a turn that nothing has come of. The words are in the message box again and leave no trace.
func stoppedEarly(t *testing.T, s *chatSession, provider chatProvider) {
	t.Helper()
	const wrong, waits, right = "Burn it all.", "And the shelf.", "Shelve it."
	before := said(s.view(s.path))
	s.sendMessage(s.path, wrong)
	receive(t, provider, s.events, wrong)
	s.chatQueue(waits, true)
	s.chatInterrupt()
	v := s.view(s.path)
	if d := s.drafts(s.path); !slices.Equal(said(v), before) || len(v.Waiting) != 0 || d.Input.Text != wrong+"\n\n"+waits {
		t.Fatalf("after an early stop: %q, waiting %+v, box %+v", said(v), v.Waiting, d)
	}
	if last := v.Items[len(v.Items)-1]; last.Kind == "rewind" {
		t.Fatalf("an early stop left a line: %+v", last)
	}
	s.sendMessage(s.path, right)
	next := receive(t, provider, s.events, right)
	if testdir.ContainsText(next.input, wrong) || testdir.ContainsText(next.input, waits) {
		t.Fatal("the model got what was taken back")
	}
	next.reply <- testdir.Text("Shelved.")
	s.chatFinish(right)
}

// commentedAgain sends words with a comment again from a console in English. The person reads the comment in English, and the
// model gets the same as the first time, with what the person changed while the words waited.
func commentedAgain(t *testing.T, s *chatSession, provider chatProvider) {
	t.Helper()
	const typed, changed = "Like this one.", "Unlike this one."
	const heard = "[페이지 127.0.0.1:4701에서 고른 것]\n\n> 100% <b>\n\n> `<b>100%</b>`\n\n"
	const seen = "[Picked from the page 127.0.0.1:4701]\n\n> 100% <b>\n\n> `<b>100%</b>`\n\n"
	comments := json.RawMessage(`[{"path":"","line":0,"range":"","quote":"100% <b>","text":"","page":{"at":"127.0.0.1:4701","local":true,"code":"<b>100%</b>"}}]`)
	s.call("PUT", "/api/settings/console", map[string]string{"language": "en"}, 200)
	send := func(text string, comments json.RawMessage) {
		t.Helper()
		s.call("POST", s.path+"/messages", map[string]any{"text": text, "comments": comments}, 200)
		req := receive(t, provider, s.events, text)
		if !testdir.HasMessage(req.input, "user", heard+text) {
			t.Fatalf("the model did not get the comment as before: %+v", req.input.Items[len(req.input.Items)-1])
		}
		req.reply <- testdir.Text("Alike.")
		s.chatFinish(seen + text)
	}
	send(typed, comments)
	back := s.goBack(s.path, startedTurn(t, s.view(s.path), "[Picked from the page 127.0.0.1:4701]"), "talk", 200)
	box := s.drafts(s.path).Input
	var kept any
	if err := json.Unmarshal(box.Comments, &kept); err != nil || box.Text != typed {
		t.Fatalf("the message box after going back: %+v (%v)", box, err)
	}
	// The screen writes the same comments in its own way.
	s.call("PUT", s.path+"/drafts", map[string]any{"input": map[string]any{"text": typed, "comments": kept}}, 200)
	s.call("POST", fmt.Sprintf("%s/rewound/%d/undo", s.path, back.Rewind), map[string]any{}, 200)
	if left := s.drafts(s.path).Input; left.Text != "" || string(left.Comments) != "[]" {
		t.Fatalf("the message box after it was taken back: %+v", left)
	}
	send(typed, box.Comments)

	const work = "Go on."
	s.sendMessage(s.path, work)
	working := receive(t, provider, s.events, work)
	s.call("POST", s.path+"/messages", map[string]any{"text": typed, "comments": comments, "later": true}, 200)
	waits := s.view(s.path).Waiting[0]
	if waits.Body != seen+typed || waits.Again == nil || waits.Again.Text != typed {
		t.Fatalf("the waiting word: %+v", waits)
	}
	s.call("PUT", fmt.Sprintf("%s/words/%d", s.path, waits.Seq), map[string]string{"was": waits.Body, "text": changed}, 200)
	working.reply <- testdir.Text("Gone on.")
	last := receive(t, provider, s.events, changed)
	if !testdir.HasMessage(last.input, "user", heard+changed) {
		t.Fatalf("the model did not get the changed words after their comment: %+v", last.input.Items[len(last.input.Items)-1])
	}
	last.reply <- testdir.Text("Unlike.")
	s.chatFinish(seen + changed)

	var begun struct{ ID, Title string }
	if err := json.Unmarshal(s.call("POST", "/api/conversations", map[string]any{"project": s.view(s.path).Project, "model": s.view(s.path).Model, "text": typed, "comments": box.Comments}, 200), &begun); err != nil {
		t.Fatal(err)
	}
	fresh := receive(t, provider, s.events, "a new conversation")
	if !testdir.HasMessage(fresh.input, "user", heard+typed) || begun.Title != "[Picked from the page 127.0.0.1:4701]" {
		t.Fatalf("the new conversation %+v does not begin with the comment: %+v", begun, fresh.input.Items)
	}
	fresh.reply <- testdir.Text("Alike.")
	s.waitReply(s.events, "/api/conversations/"+begun.ID, "Alike.")
}

// checkWentBack checks that a request goes on from what the model got before the last word of an earlier one.
func checkWentBack(t *testing.T, got, earlier codex.Request, gone ...string) {
	t.Helper()
	kept := earlier.Items[:len(earlier.Items)-1]
	if len(got.Items) <= len(kept) {
		t.Fatalf("the request is shorter than what was kept: %+v", got.Items)
	}
	for i, item := range kept {
		want, _ := json.Marshal(item)
		if now, _ := json.Marshal(got.Items[i]); string(now) != string(want) {
			t.Fatalf("item %d changed:\n%s\nwant\n%s", i, now, want)
		}
	}
	for _, text := range gone {
		if testdir.ContainsText(got, text) {
			t.Errorf("the model still gets %q", text)
		}
	}
	if !testdir.ContainsText(got, "사람이 대화를 여기로 되감았다") {
		t.Error("the model does not hear that the person went back")
	}
}

func startedTurn(t *testing.T, v conversation.View, text string) int {
	t.Helper()
	for _, w := range v.Words {
		if w.Starts && w.Summary == text {
			return w.Seq
		}
	}
	t.Fatalf("cannot go back to %q", text)
	return 0
}

// said lists the words of a conversation in their order.
func said(v conversation.View) (words []string) {
	for _, i := range v.Items {
		if i.Kind == "human" || i.Kind == "assistant" {
			words = append(words, i.Text)
		}
	}
	return words
}
