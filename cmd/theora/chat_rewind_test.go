package main_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/lang"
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
	planLanguage(t, s, provider)
	commentedAgain(t, s, provider)
	for _, tt := range []struct{ language, refusal, missing string }{
		{"en", "Not run in plan mode. Include it in the plan if needed.", "base has no check definition"},
		{"ja", "プランモードのため実行しませんでした。必要ならプランに含めてください。", "ベースにチェック定義がありません。"},
		{"zh", "计划模式下未执行。如有需要，请写入计划。", "基准分支中没有检查定义"},
	} {
		t.Run(tt.language, func(t *testing.T) {
			j := consoleAddJob(t, home, profile, projectRepo(t))
			s.call("PUT", "/api/settings/console", wire{"language": tt.language}, 200)
			defer s.call("PUT", "/api/settings/console", wire{"language": "ko"}, 200)
			checkTranslatedNotice(t, s, provider, j, tt.refusal, tt.missing)
		})
	}
}

// A Task fails before starting its first check. Its notice and a refused tool call
// must reach the model and the person unchanged, including after another language change.
func checkTranslatedNotice(t *testing.T, s *chatSession, provider chatProvider, j *consoleJob, refusal, missing string) {
	t.Helper()
	checkMissingDefinition(t, j, missing)
	var chat struct{ ID string }
	data := s.call("POST", "/api/conversations", wire{"project": j.repo, "model": modelTarget("openai", "chat"), "task": j.id, "text": "Check this task.", "planning": true}, 200)
	if err := json.Unmarshal(data, &chat); err != nil {
		t.Fatal(err)
	}
	path := "/api/conversations/" + chat.ID
	req := receive(t, provider, s.events, "Task notice")
	var notice string
	for _, item := range s.view(path).Items {
		if item.Kind == "notice" && item.Task == j.id {
			notice = item.Text
		}
	}
	if !strings.Contains(notice, missing) || hasHangul(notice) || !testdir.HasMessage(req.input, "user", notice) {
		t.Fatalf("Task notice: %q", notice)
	}
	req.reply <- testdir.CallReply("write", "path", "hello", "content", "hello")
	next := receive(t, provider, s.events, "refusal")
	result, _, _ := strings.Cut(testdir.ToolOutput(next.input, ""), "\nusage:")
	if result != "error: "+refusal {
		t.Fatalf("tool refusal: %q", result)
	}
	next.reply <- testdir.Text("Understood.")
	s.waitReply(s.events, path, "Understood.")
	checkStoredNotice(t, s, path, notice, result)
	s.call("PUT", "/api/settings/console", wire{"language": "ko"}, 200)
	checkStoredNotice(t, s, path, notice, result)
	s.sendMessage(path, "Continue.")
	last := receive(t, provider, s.events, "history after language change")
	if !testdir.HasMessage(last.input, "user", notice) || !testdir.ContainsText(last.input, result) {
		t.Fatal("the model history changed")
	}
	last.reply <- testdir.Text("Continued.")
	s.waitReply(s.events, path, "Continued.")
}

func checkStoredNotice(t *testing.T, s *chatSession, path, notice, result string) {
	t.Helper()
	v := s.view(path)
	if !hasNotice(v, notice) || !slices.ContainsFunc(toolSteps(v), func(step conversation.Step) bool {
		return step.Name == "write" && step.Status == "blocked" && s.toolStep(path, step.ID).Output == result
	}) {
		t.Fatal("the recorded notice or refusal changed")
	}
}

func hasHangul(text string) bool {
	return strings.ContainsFunc(text, func(r rune) bool { return r >= '가' && r <= '힣' })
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

// A new heading is visible immediately. The next desktop notification belongs to the answer.
func planLanguage(t *testing.T, s *chatSession, provider chatProvider) {
	t.Helper()
	s.call("POST", "/api/seen", wire{"ids": []string{s.view(s.path).ID}}, 200)
	s.call("PUT", s.path+"/mode", wire{"planning": true}, 200)
	app := s.desktopRequest("GET", "events")
	defer app.Body.Close()
	told := make(chan notice, 2)
	go func() {
		decoder := json.NewDecoder(app.Body)
		for {
			var event struct{ Notice *notice }
			if decoder.Decode(&event) != nil {
				return
			}
			if event.Notice != nil {
				select {
				case told <- *event.Notice:
				case <-t.Context().Done():
					return
				}
			}
		}
	}()
	s.sendMessage(s.path, "Plan the binding.")
	receive(t, provider, s.events, "plan request").reply <- testdir.CallReply("plan", "title", "Binding", "body", "Bind it.")
	card := s.chatAskPath("plan")
	if got := receive(t, told, s.events, "plan notice"); got.Body != "계획 · Binding" {
		t.Fatal(got)
	}
	s.call("PUT", "/api/settings/console", wire{"language": "en"}, 200)
	if got := s.waitAttention(s.events, s.path, "wait"); got.Line != "Plan · Binding" {
		t.Fatalf("translated plan: %+v", got)
	}
	s.call("POST", card, wire{"decision": "approve", "mode": "auto"}, 200)
	receive(t, provider, s.events, "approved plan").reply <- testdir.Text("Bound.")
	s.call("PUT", "/api/settings/console", wire{"language": "ko"}, 200)
	if got := receive(t, told, s.events, "answer after language changes"); got.Body != "Bound." {
		t.Fatalf("unexpected notification: %+v", got)
	}
	s.chatFinish("Plan the binding.")
}

// Compare what the provider received with the selected source, including fallback.
func checkPromptLanguage(t *testing.T, req codex.Request, l lang.Language) {
	t.Helper()
	doc := lang.Load("assistant.md")
	text := doc[l]
	if text == "" {
		text = doc[lang.Korean]
	}
	first, _, _ := strings.Cut(text, "\n")
	if !strings.HasPrefix(req.Instructions, first) || !slices.ContainsFunc(req.Tools, func(spec codex.ToolSpec) bool {
		return spec.Name == "task_status" && spec.Description == l.Say("Task 진행 상태를 본다.")
	}) {
		t.Fatalf("wrong instructions or tools for %s", l)
	}
}

// A canvas notice is read back from the conversation and sent with the next request.
func canvasNotice(t *testing.T, s *chatSession, provider chatProvider) string {
	t.Helper()
	const line = "Added the drawing \"Cover\" to the canvas"
	s.sendMessage(s.path, "Draw the cover.")
	drawing := receive(t, provider, s.events, "drawing")
	checkPromptLanguage(t, drawing.input, "en")
	drawing.reply <- testdir.CallReply("show_visual", "title", "Two\nLines", "html", "<p>Cover</p>")
	retry := receive(t, provider, s.events, "drawing error")
	problem, _, _ := strings.Cut(testdir.ToolOutput(retry.input, ""), "\nusage:")
	if !strings.Contains(problem, "title becomes the frame name") || !strings.Contains(problem, "must be a single line") {
		t.Fatalf("untranslated tool error: %q", problem)
	}
	s.call("PUT", "/api/settings/console", wire{"language": "ja"}, 200)
	retry.reply <- testdir.CallReply("show_visual", "title", "Cover", "html", "<p>Cover</p>")
	after := receive(t, provider, s.events, "after drawing")
	checkPromptLanguage(t, after.input, "ja")
	s.call("PUT", "/api/settings/console", wire{"language": "en"}, 200)
	after.reply <- testdir.Text("Drawn.")
	for _, step := range toolSteps(s.chatFinish("Draw the cover.")) {
		if step.Name == "show_visual" && step.Status == "failed" && s.toolStep(s.path, step.ID).Output != problem {
			t.Fatal("the tool error changed between model and screen")
		}
		if step.Visual == "Cover" {
			s.call("POST", s.path+"/canvas", wire{"visual": step.ID}, 200)
			break
		}
	}
	if !hasNotice(s.view(s.path), line) {
		t.Fatal("missing English canvas notice")
	}
	return line
}

func hasNotice(v conversation.View, text string) bool {
	return slices.ContainsFunc(v.Items, func(item conversation.Item) bool { return item.Kind == "notice" && item.Text == text })
}

// A sent comment is part of the words, including when they return to the message box.
func commentedAgain(t *testing.T, s *chatSession, provider chatProvider) {
	t.Helper()
	const typed, changed = "Like this one.", "Unlike this one."
	const seen = "[Picked from the page 127.0.0.1:4701]\n\n> 100% <b>\n\n> `<b>100%</b>`\n\n"
	comments := json.RawMessage(`[{"path":"","line":0,"range":"","quote":"100% <b>","text":"","page":{"at":"127.0.0.1:4701","local":true,"code":"<b>100%</b>"}}]`)
	s.call("PUT", "/api/settings/console", map[string]string{"language": "en"}, 200)
	line := canvasNotice(t, s, provider)
	s.call("POST", s.path+"/messages", wire{"text": typed, "comments": comments, "files": s.attach(s.path, codex.File{Name: "picture", Data: chatPicture(t).Data})}, 200)
	req := receive(t, provider, s.events, typed)
	if !testdir.HasMessage(req.input, "user", line) || !testdir.HasMessage(req.input, "user", seen+typed) {
		t.Fatal("the model and the screen got different words")
	}
	req.reply <- testdir.Text("Alike.")
	s.chatFinish(seen + typed)
	resendComment(t, s, provider, seen+typed)

	const work = "Go on."
	s.sendMessage(s.path, work)
	working := receive(t, provider, s.events, work)
	s.call("POST", s.path+"/messages", map[string]any{"text": typed, "comments": comments, "later": true}, 200)
	waits := s.view(s.path).Waiting[0]
	if waits.Body != seen+typed {
		t.Fatalf("the waiting word: %+v", waits)
	}
	s.call("PUT", fmt.Sprintf("%s/words/%d", s.path, waits.Seq), map[string]string{"was": waits.Body, "text": seen + changed}, 200)
	working.reply <- testdir.Text("Gone on.")
	last := receive(t, provider, s.events, changed)
	if !testdir.HasMessage(last.input, "user", seen+changed) {
		t.Fatalf("the model did not get the changed words after their comment: %+v", last.input.Items[len(last.input.Items)-1])
	}
	last.reply <- testdir.Text("Unlike.")
	s.chatFinish(seen + changed)

	var begun struct{ ID, Title string }
	if err := json.Unmarshal(s.call("POST", "/api/conversations", map[string]any{"project": s.view(s.path).Project, "model": s.view(s.path).Model, "text": typed, "comments": comments}, 200), &begun); err != nil {
		t.Fatal(err)
	}
	fresh := receive(t, provider, s.events, "a new conversation")
	if !testdir.HasMessage(fresh.input, "user", seen+typed) || begun.Title != "[Picked from the page 127.0.0.1:4701]" {
		t.Fatalf("the new conversation %+v does not begin with the comment: %+v", begun, fresh.input.Items)
	}
	fresh.reply <- testdir.Text("Alike.")
	s.waitReply(s.events, "/api/conversations/"+begun.ID, "Alike.")
	s.call("PUT", "/api/settings/console", map[string]string{"language": "ko"}, 200)
	if !hasNotice(s.view(s.path), line) || !slices.Contains(said(s.view(s.path)), seen+changed) || !slices.Contains(said(s.view("/api/conversations/"+begun.ID)), seen+typed) {
		t.Fatal("changing the language rewrote a sent comment")
	}
}

func resendComment(t *testing.T, s *chatSession, provider chatProvider, text string) {
	t.Helper()
	heading, _, _ := strings.Cut(text, "\n")
	back := s.goBack(s.path, startedTurn(t, s.view(s.path), heading), "talk", 200)
	box := s.drafts(s.path).Input
	if box.Text != text || len(box.Files) != 1 || string(box.Comments) != "[]" {
		t.Fatalf("the message box after going back: %+v", box)
	}
	s.call("PUT", "/api/settings/console", wire{"language": "ja"}, 200)
	s.call("POST", fmt.Sprintf("%s/rewound/%d/undo", s.path, back.Rewind), wire{}, 200)
	s.call("PUT", "/api/settings/console", wire{"language": "en"}, 200)
	if left := s.drafts(s.path).Input; left.Text != "" || len(left.Files) != 0 || string(left.Comments) != "[]" {
		t.Fatalf("the message box after it was taken back: %+v", left)
	}
	s.call("POST", s.path+"/messages", wire{"text": box.Text}, 200)
	resent := receive(t, provider, s.events, "rewound comment")
	if !testdir.HasMessage(resent.input, "user", box.Text) {
		t.Fatal("rewound words changed when sent again")
	}
	resent.reply <- testdir.Text("Alike.")
	s.chatFinish(box.Text)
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

func checkMissingDefinition(t *testing.T, j *consoleJob, missing string) {
	t.Helper()
	for _, args := range [][]string{{"rm", "theora.gate.json"}, {"commit", "-m", "Remove check definition"}} {
		if _, err := testdir.Git(j.repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	out, err := childCLI(t, j.home, j.profile, "", "run", j.id).CombinedOutput()
	if err == nil || !strings.Contains(string(out), missing) || hasHangul(string(out)) {
		t.Fatalf("run: %s (%v)", out, err)
	}
	status, err := childCLI(t, j.home, j.profile, "", "status", j.id).CombinedOutput()
	if err != nil || !strings.Contains(string(status), missing) || hasHangul(string(status)) {
		t.Fatalf("status: %s (%v)", status, err)
	}
}
