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
	for _, route := range []string{"/design/scope", "/design/delete"} {
		t.Run(route, func(t *testing.T) { checkConsoleChatChoiceChange(t, route) })
	}
}

func checkConsoleChatChoiceChange(t *testing.T, route string) {
	_, s, c, h := assistantConsole(t)
	c.wakeSettings = func(string) {}
	labels := map[string]bool{}
	c.labelLow = func(path string) error { labels[path] = true; return nil }
	c.unlabelLow = func(path string) error { delete(labels, path); return nil }
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	at := time.Now()
	folder := t.TempDir()
	model, code, err := designInitialModel(c.project)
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
	// Pause the real cloning path at the transaction clock. The same ownership
	// boundary must exclude a scope writer's read/commit/label sequence.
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
	assertConsoleChatLabelUse(t, s, chat, folder, labels)
}

func assertConsoleChatLabelUse(t *testing.T, s *store.Store, chat int64, folder string, labels map[string]bool) {
	chats, err := s.DesignChats(context.Background())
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

func checkConsoleChatLabelError(t *testing.T) {
	_, s, c, h := assistantConsole(t)
	c.wakeSettings = func(string) {}
	folder := t.TempDir()
	c.labelLow = func(path string) error {
		if path == folder {
			return fmt.Errorf("label denied")
		}
		return nil
	}
	chat, err := s.AddDesignChat(context.Background(), "sandbox", nil, time.Now())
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
