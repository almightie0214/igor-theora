package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func checkConsoleChatChoiceScope(t *testing.T) {
	testHome(t)
	for _, route := range []string{"/design/scope", "/design/delete"} {
		t.Run(route, func(t *testing.T) { checkConsoleChatChoiceChange(t, route) })
	}
}

func checkConsoleChatChoiceChange(t *testing.T, route string) {
	_, s, c, h := assistantConsole(t)
	c.wakeEngine = func(string, string) {}
	labels := map[string]bool{}
	c.labelLow = func(path string) error { labels[path] = true; return nil }
	c.unlabelLow = func(path string) error { delete(labels, path); return nil }
	ctx := contractContext(t)
	at := time.Now()
	folder := t.TempDir()
	model, code, err := designInitialModel(c.home)
	if err != nil || code != 200 {
		t.Fatal(code, err)
	}
	chat, err := s.AddDesignChat(ctx, "sandbox", nil, at)
	designOK(t, err)
	chatPost(t, h, "/design/scope", consoleRow{"chat": chat, "mode": "sandbox", "folders": []string{folder}}, 200)
	question, err := s.AcceptDesignTurn(ctx, chat, store.DesignTurnInput{Text: "new topic", Model: model, AcceptsChoices: true}, at)
	designOK(t, err)
	card := json.RawMessage(`{"questions":[{"title":"topic","options":[{"id":"new-chat","label":"new chat"}]}]}`)
	designOK(t, s.AnswerDesignTurn(ctx, question.ID, 0, "choose", store.DesignTurnMeta{Decision: card}, at))
	entered := make(chan struct{})
	hold, release := context.WithCancel(ctx)
	defer release()
	var once sync.Once
	c.now = func() time.Time { once.Do(func() { close(entered); <-hold.Done() }); return at }
	choiceDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		choiceDone <- consolePost(h, "/design/choice/answer", fmt.Sprintf(`{"chat":%d,"source_turn_id":%d,"request_id":"split","answers":[{"option_id":"new-chat"}]}`, chat, question.ID))
	}()
	select {
	case <-entered:
	case out := <-choiceDone:
		t.Fatal(out.Body.String())
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// Pause the real cloning path at the transaction clock so a scope writer must share that lock.
	if c.mu.TryLock() {
		c.mu.Unlock()
		release()
		<-choiceDone
		t.Fatal("choice cloning does not share the scope/label lock")
	}
	body := consoleRow{"chat": chat}
	if route == "/design/scope" {
		body["mode"] = "sandbox"
		body["folders"] = []string{}
	}
	data, err := json.Marshal(body)
	designOK(t, err)
	changeDone := make(chan *httptest.ResponseRecorder, 1)
	go func() { changeDone <- consolePost(h, route, string(data)) }()
	release()
	select {
	case out := <-choiceDone:
		designStatus(t, out, 200, "")
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case out := <-changeDone:
		designStatus(t, out, 200, "")
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	assertConsoleChatLabelUse(t, ctx, s, chat, folder, labels)
}

func assertConsoleChatLabelUse(t *testing.T, ctx context.Context, s *store.Store, chat int64, folder string, labels map[string]bool) {
	chats, err := s.DesignChats(ctx)
	designOK(t, err)
	found := false
	for _, row := range chats {
		if row.ID != chat && len(row.Folders) == 1 && row.Folders[0] == folder {
			found = true
		}
	}
	if !found || !labels[folder] {
		t.Fatal("cloned chat lost its folder label", chats, labels)
	}
}

func checkConsoleChatSharedDefaults(t *testing.T) {
	testHome(t)
	home := projectHome(t)
	_, _, c, h := assistantConsole(t)
	b, sb := executionTestProject(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	c.wakeEngine = func(string, string) {}
	labels := map[string]bool{}
	c.labelLow = func(path string) error { labels[path] = true; return nil }
	c.unlabelLow = func(path string) error { delete(labels, path); return nil }
	folder := t.TempDir()
	chatPost(t, h, "/settings/assistant", consoleRow{"mode": "sandbox", "folders": []string{folder}, "detect_threshold": 0.8}, 200)
	id := consoleProjectSources(c.home).Sources[1].ID
	chatPost(t, h, "/design/send?project="+id, consoleRow{"chat": 0, "text": "new chat"}, 200)
	ctx := contractContext(t)
	chats, err := sb.DesignChats(ctx)
	designOK(t, err)
	if len(chats) != 1 || len(chats[0].Folders) != 1 || chats[0].Folders[0] != folder || !labels[folder] {
		t.Fatal("external chat did not copy labeled defaults", chats, labels)
	}
	chatPost(t, h, "/settings/assistant", consoleRow{"mode": "sandbox", "folders": []string{}, "detect_threshold": 0.8}, 200)
	chat, turns, err := sb.DesignChat(ctx, chats[0].ID)
	designOK(t, err)
	if len(chat.Folders) != 1 || chat.Folders[0] != folder || !labels[folder] {
		t.Fatal("default removal released another project's folder", chat, labels)
	}
	designOK(t, sb.AnswerDesignTurn(ctx, turns[0].ID, 0, "done", store.DesignTurnMeta{}, c.now()))
	chatPost(t, h, "/design/delete?project="+id, consoleRow{"chat": chat.ID}, 200)
	if labels[folder] {
		t.Fatal("last user removed but folder still labeled", labels)
	}
}

func checkConsoleChatLabelError(t *testing.T) {
	testHome(t)
	_, s, c, h := assistantConsole(t)
	c.wakeEngine = func(string, string) {}
	folder := t.TempDir()
	c.labelLow = func(path string) error {
		if path == folder {
			return fmt.Errorf("label denied")
		}
		return nil
	}
	chat, err := s.AddDesignChat(contractContext(t), "sandbox", nil, time.Now())
	designOK(t, err)
	out := consolePost(h, "/design/scope", fmt.Sprintf(`{"chat":%d,"mode":"sandbox","folders":[%q]}`, chat, folder))
	designStatus(t, out, 200, "")
	var result struct {
		Warnings []struct {
			Folder string
			Error  string
		}
	}
	designOK(t, json.Unmarshal(out.Body.Bytes(), &result))
	if len(result.Warnings) != 1 || result.Warnings[0].Folder != filepath.Clean(folder) || result.Warnings[0].Error != "label denied" {
		t.Fatal(out.Body.String())
	}
}

// A settings writer pauses after its chat snapshot, inside the label callback.
// Telegram admission must use that same lock, then copy the new defaults instead of the folder just unlabelled.
func checkConsoleChatTelegramScope(t *testing.T) {
	testHome(t)
	t.Run("admission first", checkTelegramScopeAdmission)
	for _, text := range []string{"hello", "/compact", "/reset"} {
		t.Run(text, func(t *testing.T) {
			_, s, c, h := assistantConsole(t)
			c.wakeEngine = func(string, string) {}
			ctx := contractContext(t)
			folder := t.TempDir()
			labels := map[string]bool{}
			c.labelLow = func(path string) error { labels[path] = true; return nil }
			c.unlabelLow = func(path string) error { delete(labels, path); return nil }
			settings := func(folders string) *httptest.ResponseRecorder {
				return consolePost(h, "/settings/assistant", `{"mode":"sandbox","folders":`+folders+`,"detect_threshold":0.8}`)
			}
			designStatus(t, settings(fmt.Sprintf("[%q]", folder)), 200, "")
			// A deleted Telegram room must not retain defaults when it is recreated.
			id, err := s.TelegramChat(ctx, "sandbox", []string{folder}, time.Now())
			designOK(t, err)
			chatPost(t, h, "/design/delete", consoleRow{"chat": id}, 200)
			entered := make(chan bool, 1)
			hold, release := context.WithCancel(ctx)
			defer release()
			c.unlabelLow = func(path string) error {
				delete(labels, path)
				if path == folder {
					held := !c.telegram.chatMu.TryLock()
					if !held {
						c.telegram.chatMu.Unlock()
					}
					entered <- held
					<-hold.Done()
				}
				return nil
			}
			settingsDone := make(chan *httptest.ResponseRecorder, 1)
			go func() { settingsDone <- settings("[]") }()
			select {
			case held := <-entered:
				if !held {
					release()
					<-settingsDone
					t.Fatal("settings snapshot and labels are not serialized with Telegram")
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			requestDone := make(chan string, 1)
			go func() {
				if text == "/reset" {
					requestDone <- c.telegram.resetChat(ctx, s, time.Now())
					return
				}
				result, handled := c.telegram.assistantRequest(ctx, s, &telegramMessage{ID: 1, Chat: telegramChat{ID: 42}, Text: text}, time.Now())
				if !handled {
					result = "not handled"
				}
				requestDone <- result
			}()
			release()
			select {
			case out := <-settingsDone:
				designStatus(t, out, 200, "")
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			select {
			case result := <-requestDone:
				want := ""
				if text == "/reset" {
					want = "대화 문맥을 초기화했습니다"
				}
				if result != want {
					t.Fatal(result)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			chats, err := s.DesignChats(ctx)
			designOK(t, err)
			if len(chats) != 1 || chats[0].Kind != "telegram" || len(chats[0].Folders) != 0 || labels[folder] {
				t.Fatal(chats, labels)
			}

		})
	}
}

// Pauses the store's first context observation after Telegram loaded defaults, without a production test hook.
type chatReadContext struct {
	context.Context
	once    sync.Once
	entered chan struct{}
	hold    context.Context
}

func (c *chatReadContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.entered); <-c.hold.Done() })
	return c.Context.Done()
}
func checkTelegramScopeAdmission(t *testing.T) {
	testHome(t)
	_, s, c, h := assistantConsole(t)
	c.wakeEngine = func(string, string) {}
	ctx := contractContext(t)
	folder := t.TempDir()
	labels := map[string]bool{}
	c.labelLow = func(path string) error { labels[path] = true; return nil }
	c.unlabelLow = func(path string) error { delete(labels, path); return nil }
	chatPost(t, h, "/settings/assistant", consoleRow{"mode": "sandbox", "folders": []string{folder}, "detect_threshold": 0.8}, 200)
	hold, release := context.WithCancel(ctx)
	defer release()
	read := &chatReadContext{Context: ctx, entered: make(chan struct{}), hold: hold}
	inputDone := make(chan string, 1)
	go func() {
		out, _ := c.telegram.assistantRequest(read, s, &telegramMessage{ID: 1, Chat: telegramChat{ID: 42}, Text: "hello"}, time.Now())
		inputDone <- out
	}()
	select {
	case <-read.entered:
	case out := <-inputDone:
		t.Fatal(out)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if c.telegram.chatMu.TryLock() {
		c.telegram.chatMu.Unlock()
		release()
		<-inputDone
		t.Fatal("Telegram defaults read is outside the scope/label boundary")
	}
	settingsDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		settingsDone <- consolePost(h, "/settings/assistant", `{"mode":"sandbox","folders":[],"detect_threshold":0.8}`)
	}()
	release()
	select {
	case out := <-inputDone:
		if out != "" {
			t.Fatal(out)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case out := <-settingsDone:
		designStatus(t, out, 200, "")
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	chats, err := s.DesignChats(ctx)
	designOK(t, err)
	if len(chats) != 1 || len(chats[0].Folders) != 1 || chats[0].Folders[0] != folder || !labels[folder] {
		t.Fatal(chats, labels)
	}
}
