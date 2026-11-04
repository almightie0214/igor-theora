package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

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

func checkConsoleChatScopeSerialization(t *testing.T) {
	testHome(t)
	t.Run("settings first", checkConsoleSettingsFirst)
	t.Run("admission first", checkConsoleAdmissionFirst)
}

func checkConsoleSettingsFirst(t *testing.T) {
	_, s, c, h := assistantConsole(t)
	c.wakeEngine = func(string, string) {}
	ctx := contractContext(t)
	folder := t.TempDir()
	labels := map[string]bool{}
	c.labelLow = func(path string) error { labels[path] = true; return nil }
	c.unlabelLow = func(path string) error { delete(labels, path); return nil }
	chatPost(t, h, "/settings/assistant", consoleRow{"mode": "sandbox", "folders": []string{folder}, "detect_threshold": 0.8}, 200)
	entered := make(chan struct{})
	hold, release := context.WithCancel(ctx)
	defer release()
	c.unlabelLow = func(path string) error {
		delete(labels, path)
		if path == folder {
			close(entered)
			<-hold.Done()
		}
		return nil
	}
	settingsDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		settingsDone <- consolePost(h, "/settings/assistant", `{"mode":"sandbox","folders":[],"detect_threshold":0.8}`)
	}()
	awaitSignal(t, entered)
	if c.mu.TryLock() {
		c.mu.Unlock()
		release()
		awaitScopeResponse(t, ctx, settingsDone)
		t.Fatal("settings snapshot and labels are not serialized")
	}
	requestDone := make(chan *httptest.ResponseRecorder, 1)
	started := make(chan struct{})
	go func() {
		body := &scopeSignalReader{Reader: strings.NewReader(`{"chat":0,"text":"new chat"}`), entered: started}
		request := httptest.NewRequest("POST", "http://localhost:1234/design/send", body).WithContext(ctx)
		request.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		h.ServeHTTP(out, request)
		requestDone <- out
	}()
	awaitSignal(t, started)
	release()
	designStatus(t, awaitScopeResponse(t, ctx, settingsDone), 200, "")
	designStatus(t, awaitScopeResponse(t, ctx, requestDone), 200, "")
	chats, err := s.DesignChats(ctx)
	designOK(t, err)
	if len(chats) != 1 || len(chats[0].Folders) != 0 || labels[folder] {
		t.Fatal(chats, labels)
	}
}

type scopeSignalReader struct {
	io.Reader
	once    sync.Once
	entered chan struct{}
}

func (r *scopeSignalReader) Read(p []byte) (int, error) {
	r.once.Do(func() { close(r.entered) })
	return r.Reader.Read(p)
}

func awaitScopeResponse(t *testing.T, ctx context.Context, done <-chan *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	t.Helper()
	select {
	case out := <-done:
		return out
	case <-ctx.Done():
		t.Fatal(ctx.Err())
		return nil
	}
}

// Pause the first store context observation inside the admission lock, after defaults were read.
type chatReadContext struct {
	context.Context
	mu      *sync.Mutex
	once    sync.Once
	entered chan struct{}
	hold    context.Context
}

func (c *chatReadContext) Done() <-chan struct{} {
	if c.mu.TryLock() {
		c.mu.Unlock()
	} else {
		c.once.Do(func() { close(c.entered); <-c.hold.Done() })
	}
	return c.Context.Done()
}

func checkConsoleAdmissionFirst(t *testing.T) {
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
	read := &chatReadContext{Context: ctx, mu: &c.mu, entered: make(chan struct{}), hold: hold}
	inputDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		req := httptest.NewRequest("POST", "http://localhost:1234/design/send", strings.NewReader(`{"chat":0,"text":"new chat"}`)).WithContext(read)
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		inputDone <- out
	}()
	select {
	case <-read.entered:
	case out := <-inputDone:
		t.Fatal("admission did not hold scope lock", out.Body.String())
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	settingsDone := make(chan *httptest.ResponseRecorder, 1)
	started := make(chan struct{})
	go func() {
		close(started)
		settingsDone <- consolePost(h, "/settings/assistant", `{"mode":"sandbox","folders":[],"detect_threshold":0.8}`)
	}()
	awaitSignal(t, started)
	release()
	designStatus(t, awaitScopeResponse(t, ctx, inputDone), 200, "")
	designStatus(t, awaitScopeResponse(t, ctx, settingsDone), 200, "")
	chats, err := s.DesignChats(ctx)
	designOK(t, err)
	if len(chats) != 1 || len(chats[0].Folders) != 1 || chats[0].Folders[0] != folder || !labels[folder] {
		t.Fatal(chats, labels)
	}
}
